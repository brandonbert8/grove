package openapi

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	grove "github.com/brandonbert8/grove/packages/core"
	"github.com/brandonbert8/grove/packages/router"
)

type refAddress struct {
	City string `json:"city" validate:"required"`
}

type refUser struct {
	Name    string         `json:"name" validate:"required"`
	Address refAddress     `json:"address"`
	Friends []refUser      `json:"friends,omitempty"`
	Parent  *refUser       `json:"parent,omitempty"`
	Tags    []string       `json:"tags,omitempty"`
	Meta    map[string]any `json:"meta,omitempty"`
}

type recursiveNode struct {
	Name     string          `json:"name"`
	Children []recursiveNode `json:"children,omitempty"`
}

func TestSchemaForRecursiveTypeTerminates(t *testing.T) {
	s := SchemaFor[recursiveNode]()
	props, _ := s["properties"].(map[string]any)
	children, _ := props["children"].(JSONSchema)
	items, _ := children["items"].(JSONSchema)
	if items["type"] != "object" {
		t.Fatalf("recursive node should collapse to object, got %v", items)
	}
}

func TestSchemaForAnyIsObject(t *testing.T) {
	if s := SchemaFor[any](); s["type"] != "object" {
		t.Fatalf("SchemaFor[any] = %v, want object", s)
	}
}

func defByName(t *testing.T, defs map[string]any, typeName string) (string, map[string]any) {
	t.Helper()
	for name, raw := range defs {
		if strings.Contains(name, "_"+typeName+"_") {
			schema, _ := raw.(map[string]any)
			return name, schema
		}
	}
	t.Fatalf("missing component for %s in %v", typeName, defs)
	return "", nil
}

func TestSchemaRefForUsesRefsAndBreaksCycles(t *testing.T) {
	root, defs := SchemaRefFor[refUser]()
	rootRef, _ := root["$ref"].(string)
	if !strings.Contains(rootRef, "refUser") {
		t.Fatalf("root = %v, want refUser $ref", root)
	}
	if len(defs) != 2 {
		t.Fatalf("defs = %v, want refUser + refAddress", defs)
	}

	_, user := defByName(t, defs, "refUser")
	defByName(t, defs, "refAddress")
	props, _ := user["properties"].(map[string]any)

	addr, _ := props["address"].(JSONSchema)
	if ref, _ := addr["$ref"].(string); !strings.Contains(ref, "refAddress") {
		t.Fatalf("address = %v, want refAddress $ref", addr)
	}

	friends, _ := props["friends"].(JSONSchema)
	items, _ := friends["items"].(JSONSchema)
	if items["$ref"] != rootRef {
		t.Fatalf("friends.items = %v, want %q (cycle)", items, rootRef)
	}

	parent, _ := props["parent"].(JSONSchema)
	anyOf, _ := parent["anyOf"].([]any)
	if len(anyOf) != 2 {
		t.Fatalf("parent = %v, want anyOf ref+null", parent)
	}
}

func TestWithBodyAndResponseEmitRefs(t *testing.T) {
	app := grove.New()
	app.RouteDoc("POST", "/users", func(c router.Context) error { return nil },
		grove.WithSummary("Create user"),
		WithBody[refUser](),
		WithResponse[refUser](201, "created"),
	)

	s := Build(app, Info{Title: "Demo", Version: "1.0.0"})
	raw, err := s.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	schemas, _ := doc["components"].(map[string]any)["schemas"].(map[string]any)
	if _, ok := defByNameOK(schemas, "refUser"); !ok {
		t.Fatalf("missing refUser component: %v", schemas)
	}
	if _, ok := defByNameOK(schemas, "refAddress"); !ok {
		t.Fatalf("missing refAddress component: %v", schemas)
	}

	post, _ := doc["paths"].(map[string]any)["/users"].(map[string]any)["post"].(map[string]any)
	body, _ := post["requestBody"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
	if ref, _ := body["$ref"].(string); !strings.Contains(ref, "refUser") {
		t.Fatalf("requestBody schema = %v, want refUser $ref", body)
	}
	resp, _ := post["responses"].(map[string]any)["201"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
	if resp["$ref"] != body["$ref"] {
		t.Fatalf("response schema = %v, want same ref as body", resp)
	}
}

func defByNameOK(defs map[string]any, typeName string) (map[string]any, bool) {
	for name, raw := range defs {
		if strings.Contains(name, "_"+typeName+"_") {
			schema, _ := raw.(map[string]any)
			return schema, true
		}
	}
	return nil, false
}

func TestMountRefreshesAfterAppSchemeRegistration(t *testing.T) {
	const name = "lateAppSchemeTest"
	app := grove.New()
	Mount(app, "/openapi.json", Info{Title: "Demo", Version: "1.0.0"})
	app.RouteDoc("GET", "/secure", func(c router.Context) error { return nil },
		grove.WithSummary("Secure"), grove.WithSecurity(name))

	fetch := func() map[string]any {
		rec := httptest.NewRecorder()
		app.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/openapi.json", nil))
		var doc map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		return doc
	}

	components := func(doc map[string]any) map[string]any {
		m, _ := doc["components"].(map[string]any)
		return m
	}
	if schemes, _ := components(fetch())["securitySchemes"].(map[string]any); schemes[name] != nil {
		t.Fatalf("scheme present before registration: %v", schemes)
	}
	app.RegisterSecurityScheme(name, grove.SecurityScheme{Type: "apiKey"})
	schemes, _ := components(fetch())["securitySchemes"].(map[string]any)
	if schemes[name] == nil {
		t.Fatalf("cached spec did not refresh after app scheme registration: %v", schemes)
	}
}

func TestAppScopedSecuritySchemeWins(t *testing.T) {
	const name = "appScopedAuthTest"
	RegisterSecurityScheme(name, SecurityScheme{Type: "http", Scheme: "basic"})

	app := grove.New()
	app.RegisterSecurityScheme(name, grove.SecurityScheme{Type: "apiKey"})
	app.RouteDoc("GET", "/secure", func(c router.Context) error { return nil },
		grove.WithSummary("Secure"), grove.WithSecurity(name))

	raw, err := Build(app, Info{Title: "Demo", Version: "1.0.0"}).JSON()
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	got, _ := doc["components"].(map[string]any)["securitySchemes"].(map[string]any)[name].(map[string]any)
	if got["type"] != "apiKey" {
		t.Fatalf("app-scoped scheme = %v, want apiKey", got)
	}

	other := grove.New()
	other.RouteDoc("GET", "/secure", func(c router.Context) error { return nil },
		grove.WithSummary("Secure"), grove.WithSecurity(name))
	raw, err = Build(other, Info{Title: "Demo", Version: "1.0.0"}).JSON()
	if err != nil {
		t.Fatal(err)
	}
	doc = nil
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	got, _ = doc["components"].(map[string]any)["securitySchemes"].(map[string]any)[name].(map[string]any)
	if got["type"] != "http" {
		t.Fatalf("global scheme = %v, want http fallback", got)
	}
}
