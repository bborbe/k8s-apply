// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestApplicationStageTags(t *testing.T) {
	field, ok := reflect.TypeOf(application{}).FieldByName("Stage")
	if !ok {
		t.Fatal("application has no Stage field")
	}
	if got := field.Tag.Get("arg"); got != "stage" {
		t.Errorf("Stage arg tag = %q, want %q", got, "stage")
	}
	if got := field.Tag.Get("env"); got != "STAGE" {
		t.Errorf("Stage env tag = %q, want %q", got, "STAGE")
	}
}

func TestApplicationResolveNamespaceUsesNamespaceOverride(t *testing.T) {
	app := &application{Namespace: "override-ns"}

	got, err := app.resolveNamespace(context.Background(), filepath.Join(t.TempDir(), "missing"))
	if err != nil {
		t.Fatalf("resolveNamespace returned error: %v", err)
	}
	if got != "override-ns" {
		t.Errorf("resolveNamespace = %q, want %q", got, "override-ns")
	}
}

func TestApplicationResolveNamespaceReadsServiceAccountFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "namespace")
	if err := os.WriteFile(path, []byte("pod-ns\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := &application{}

	got, err := app.resolveNamespace(context.Background(), path)
	if err != nil {
		t.Fatalf("resolveNamespace returned error: %v", err)
	}
	if got != "pod-ns" {
		t.Errorf("resolveNamespace = %q, want %q", got, "pod-ns")
	}
}

func TestApplicationResolveNamespaceRejectsEmptyResult(t *testing.T) {
	path := filepath.Join(t.TempDir(), "namespace")
	if err := os.WriteFile(path, []byte("  \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := &application{}

	_, err := app.resolveNamespace(context.Background(), path)
	if err == nil {
		t.Fatal("resolveNamespace returned nil error for empty namespace file")
	}
	if got := err.Error(); !strings.Contains(got, "empty") {
		t.Errorf("error = %q, want it to mention empty", got)
	}
}
