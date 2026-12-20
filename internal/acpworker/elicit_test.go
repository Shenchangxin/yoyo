package acpworker

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestElicitFormKeepsHoldAndOptionIDs(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"pm":{"type":"string","oneOf":[{"const":"bun","title":"Bun"},{"const":"npm","title":"npm"}]},"pm_custom":{"type":"string"}},"required":["pm"]}`)
	fields, ok := elicitFields(schema)
	if !ok || len(fields) != 1 || fields[0].Name != "pm" {
		t.Fatalf("fields = %+v ok=%v", fields, ok)
	}
	form := elicitForm("Which package manager?", fields)
	if !strings.Contains(form, `"hold":true`) || !strings.Contains(form, `"id":"bun"`) || strings.Contains(form, "pm_custom") {
		t.Fatalf("form = %s", form)
	}
	content, ok := elicitContent("pm: bun — Bun\nnote: operator answered", fields)
	if !ok || content["pm"] != "bun" {
		t.Fatalf("content = %#v ok=%v", content, ok)
	}
}

func TestElicitSecretFieldDeclines(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"api_key":{"type":"string"}}}`)
	if _, ok := elicitFields(schema); ok {
		t.Fatal("secret field was accepted")
	}
}
