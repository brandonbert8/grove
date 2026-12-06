package cli

import "fmt"

// crudResourceFiles is the `grove g resource <name> --crud` file set: a
// complete REST slice (list, get, create, update, delete) with path
// params, declarative validation, OpenAPI metadata and a smoke test.
func crudResourceFiles(name string) map[string]string {
	return map[string]string{
		"module.go":        crudModuleFile(name),
		"service.go":       crudServiceFile(name, title(name)),
		"controller.go":    crudControllerFile(name),
		"resource_test.go": crudResourceTestFile(name),
	}
}

// crudServiceFile renders an in-memory CRUD service. The Record type uses
// an int id so path binding validates it (gte=1) without string parsing.
func crudServiceFile(pkg, typ string) string {
	return fmt.Sprintf(`package %[1]s

import (
	"sort"
	"sync"

	grove "github.com/brandonbert8/grove/packages/core"
)

// Record is one %[1]s item.
type Record struct {
	ID   int    `+"`json:\"id\"`"+`
	Name string `+"`json:\"name\"`"+`
}

// %[2]sService is the %[1]s business-logic service.
type %[2]sService struct {
	mu    sync.RWMutex
	items map[int]Record
	seq   int
}

// New%[2]sService builds the service.
func New%[2]sService() *%[2]sService {
	return &%[2]sService{items: map[int]Record{}}
}

// ServiceName identifies the service for logs and diagnostics.
func (s *%[2]sService) ServiceName() string { return "%[1]s" }

// List returns every record ordered by id.
func (s *%[2]sService) List() []Record {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Record, 0, len(s.items))
	for _, r := range s.items {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Get returns one record or a typed 404.
func (s *%[2]sService) Get(id int) (Record, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.items[id]
	if !ok {
		return Record{}, grove.NotFound("%[1]s not found")
	}
	return r, nil
}

// Create stores a new record.
func (s *%[2]sService) Create(name string) Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	r := Record{ID: s.seq, Name: name}
	s.items[r.ID] = r
	return r
}

// Update replaces a record's mutable fields.
func (s *%[2]sService) Update(id int, name string) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.items[id]
	if !ok {
		return Record{}, grove.NotFound("%[1]s not found")
	}
	r.Name = name
	s.items[id] = r
	return r, nil
}

// Delete removes a record or returns a typed 404.
func (s *%[2]sService) Delete(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.items[id]; !ok {
		return grove.NotFound("%[1]s not found")
	}
	delete(s.items, id)
	return nil
}
`, pkg, typ)
}

// crudControllerFile renders the controller: List is a plain handler,
// while Get/Update/Delete bind the path param and Create/Update bind a
// validated DTO. The status lives in the route table, not the handler.
func crudControllerFile(pkg string) string {
	t := title(pkg)
	dto := "// CreateInput is the POST /" + pkg + " DTO.\n" +
		"type CreateInput struct {\n\tName string `json:\"name\" validate:\"required,min=2,max=80\"`\n}\n\n" +
		"// UpdateInput is the PUT /" + pkg + "/{id} DTO.\n" +
		"type UpdateInput struct {\n\tName string `json:\"name\" validate:\"required,min=2,max=80\"`\n}\n\n" +
		"// ItemParams binds the {id} path parameter.\n" +
		"type ItemParams struct {\n\tID int `path:\"id\" validate:\"gte=1\"`\n}\n"
	return fmt.Sprintf(`package %[1]s

import (
	"github.com/brandonbert8/grove/packages/router"
)

`+dto+`
// %[2]sController serves the %[1]s routes (the @Controller() equivalent).
// Its methods are wired into a grove.ControllerDef in module.go.
type %[2]sController struct{ svc *%[2]sService }

// New%[2]sController builds the controller with constructor injection.
func New%[2]sController(svc *%[2]sService) *%[2]sController {
	return &%[2]sController{svc: svc}
}

// List answers GET /%[1]s.
func (c *%[2]sController) List(ctx router.Context) error {
	return ctx.JSON(200, c.svc.List())
}

// Get answers GET /%[1]s/{id}.
func (c *%[2]sController) Get(ctx router.Context, p ItemParams) (any, error) {
	return c.svc.Get(p.ID)
}

// Create answers POST /%[1]s with a validated DTO.
func (c *%[2]sController) Create(ctx router.Context, in CreateInput) (any, error) {
	return c.svc.Create(in.Name), nil
}

// Update answers PUT /%[1]s/{id} with a validated DTO + path param.
func (c *%[2]sController) Update(ctx router.Context, in UpdateInput, p ItemParams) (any, error) {
	return c.svc.Update(p.ID, in.Name)
}

// Delete answers DELETE /%[1]s/{id} with 204 on success.
func (c *%[2]sController) Delete(ctx router.Context, p ItemParams) (any, error) {
	if err := c.svc.Delete(p.ID); err != nil {
		return nil, err
	}
	return nil, nil
}
`, pkg, t)
}

// crudModuleFile wires the CRUD controller. The grove:providers and
// grove:endpoints anchors stay so later generators can patch the file.
func crudModuleFile(name string) string {
	t := title(name)
	return fmt.Sprintf(`// Package %[1]s implements the %[1]s module.
package %[1]s

import (
	grove "github.com/brandonbert8/grove/packages/core"
	"github.com/brandonbert8/grove/packages/openapi"
	"github.com/brandonbert8/grove/packages/pipes"
)

// Module wires the %[1]s providers and controller. Register it with
// app.MustRegisterDefs(%[1]s.Module).
var Module = &grove.ModuleDef{
	Name: "%[1]s",
	Providers: []grove.Provider{
		grove.Singleton(New%[2]sService),
		// grove:providers
	},
	Build: grove.Build(New%[2]sController, func(ctrl *%[2]sController) grove.ControllerDef {
		return grove.Routes("/%[1]s",
			grove.GET("", ctrl.List,
				grove.WithSummary("List %[1]s"),
				openapi.WithResponse[[]Record](200, "items")),
			grove.GET("/{id}", pipes.HandlePath(ctrl.Get, 200),
				grove.WithSummary("Get a %[1]s item"),
				openapi.WithResponse[Record](200, "item"),
				grove.WithResponses(map[int]string{404: "not found"})),
			grove.POST("", grove.HandleBodyCreate(ctrl.Create),
				grove.WithSummary("Create a %[1]s item"),
				openapi.WithBody[CreateInput](),
				openapi.WithResponse[Record](201, "created item")),
			grove.PUT("/{id}", pipes.HandleBodyPath(ctrl.Update, 200),
				grove.WithSummary("Update a %[1]s item"),
				openapi.WithBody[UpdateInput](),
				openapi.WithResponse[Record](200, "updated item"),
				grove.WithResponses(map[int]string{404: "not found"})),
			grove.DELETE("/{id}", pipes.HandlePath(ctrl.Delete, 204),
				grove.WithSummary("Delete a %[1]s item"),
				grove.WithResponses(map[int]string{204: "deleted", 404: "not found"})),
			// grove:endpoints
		).WithTags("%[1]s")
	}),
}
`, name, t)
}

// crudResourceTestFile renders a smoke test that drives the whole CRUD
// lifecycle through httptest, including 404 after delete and validation.
func crudResourceTestFile(name string) string {
	t := title(name)
	return fmt.Sprintf(`package %[1]s

import (
	"fmt"
	"testing"

	"github.com/brandonbert8/grove/packages/grovtest"
)

// TestResourceSmoke boots the %[1]s module without a server and drives
// the full CRUD lifecycle through httptest.
func TestResourceSmoke(t *testing.T) {
	app := grovtest.TestingModule(t, Module)
	cli := grovtest.New(app)

	grovtest.RequireStatus(t, cli.Get(t, "/%[1]s"), 200)
	created := grovtest.RequireBody[Record](t,
		cli.Post(t, "/%[1]s", map[string]string{"name": "%[2]s item"}), 201)

	path := fmt.Sprintf("/%[1]s/%%d", created.ID)
	grovtest.RequireStatus(t, cli.Get(t, path), 200)
	updated := grovtest.RequireBody[Record](t,
		cli.Put(t, path, map[string]string{"name": "renamed"}), 200)
	if updated.Name != "renamed" {
		t.Fatalf("update did not persist: %%+v", updated)
	}

	grovtest.RequireNoContent(t, cli.Delete(t, path), 204)
	grovtest.RequireStatus(t, cli.Get(t, path), 404)
	grovtest.RequireValidationError(t,
		cli.Post(t, "/%[1]s", map[string]string{"name": "x"}), "name")
}
`, name, t)
}
