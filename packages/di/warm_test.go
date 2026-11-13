package di

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestWarmBuildsLazySingletonsOnce(t *testing.T) {
	c := New()
	singletonBuilds := 0
	transientBuilds := 0
	scopedBuilds := 0
	if err := c.RegisterSingletonFactory("singleton", func(*Container) (any, error) {
		singletonBuilds++
		return "value", nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := c.RegisterTransient("transient", func(*Container) (any, error) {
		transientBuilds++
		return "value", nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := c.RegisterScoped("scoped", func(*Container, context.Context) (any, error) {
		scopedBuilds++
		return "value", nil
	}); err != nil {
		t.Fatal(err)
	}

	if err := c.Warm(); err != nil {
		t.Fatalf("Warm() = %v", err)
	}
	if singletonBuilds != 1 {
		t.Fatalf("singleton builds = %d, want 1", singletonBuilds)
	}
	if transientBuilds != 0 {
		t.Fatalf("transient builds = %d, want 0", transientBuilds)
	}
	if scopedBuilds != 0 {
		t.Fatalf("scoped builds = %d, want 0", scopedBuilds)
	}

	if err := c.Warm(); err != nil {
		t.Fatalf("second Warm() = %v", err)
	}
	if singletonBuilds != 1 {
		t.Fatalf("singleton rebuilt on second Warm: %d builds", singletonBuilds)
	}
}

func TestWarmAggregatesFailures(t *testing.T) {
	c := New()
	goodBuilt := false
	if err := c.RegisterSingletonFactory("bad", func(*Container) (any, error) {
		return nil, errors.New("boom")
	}); err != nil {
		t.Fatal(err)
	}
	if err := c.RegisterSingletonFactory("good", func(*Container) (any, error) {
		goodBuilt = true
		return "ok", nil
	}); err != nil {
		t.Fatal(err)
	}

	err := c.Warm()
	if err == nil || !strings.Contains(err.Error(), `"bad"`) || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Warm() = %v, want bad provider failure", err)
	}
	if !goodBuilt {
		t.Fatal("Warm must keep going after a failure so every problem is reported")
	}
}
