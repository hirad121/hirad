package doctor

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/hirad121/hirad/internal/check"
)

// The golden text IS the public contract for schema_version 1. If this test
// fails, either revert the change or bump SchemaVersion on purpose.
const goldenJSON = `{
  "schema_version": 1,
  "command": "doctor",
  "tool_version": "1.2.3",
  "ok": false,
  "summary": {
    "ok": 1,
    "missing": 1,
    "broken": 0,
    "timed_out": 0,
    "not_checked": 0,
    "slow": 1,
    "warnings": 0
  },
  "checks": [
    {
      "id": "git",
      "name": "Git",
      "group": "core",
      "required": true,
      "status": "ok",
      "version": "2.46.0",
      "detail": "",
      "hint": "",
      "duration_ms": 2400,
      "slow": true
    },
    {
      "id": "winget",
      "name": "winget",
      "group": "core",
      "required": true,
      "status": "missing",
      "version": "",
      "detail": "winget not found on PATH",
      "hint": "install App Installer",
      "duration_ms": 3,
      "slow": false
    }
  ]
}
`

func goldenResults() []check.Result {
	return []check.Result{
		{ID: "git", Name: "Git", Group: "core", Required: true, Status: check.StatusOK, Version: "2.46.0",
			Detail: "must not appear", Hint: "must not appear", Duration: 2400 * time.Millisecond, Slow: true},
		{ID: "winget", Name: "winget", Group: "core", Required: true, Status: check.StatusMissing,
			Detail: "winget not found on PATH", Hint: "install App Installer", Duration: 3 * time.Millisecond},
	}
}

func TestRenderJSONGolden(t *testing.T) {
	var buf bytes.Buffer
	if err := RenderJSON(&buf, goldenResults(), "1.2.3"); err != nil {
		t.Fatal(err)
	}
	if buf.String() != goldenJSON {
		t.Errorf("JSON schema changed.\n got:\n%s\nwant:\n%s", buf.String(), goldenJSON)
	}
}

func TestRenderJSONEmptyChecksIsArrayNotNull(t *testing.T) {
	var buf bytes.Buffer
	if err := RenderJSON(&buf, nil, "dev"); err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if arr, ok := doc["checks"].([]any); !ok || len(arr) != 0 {
		t.Errorf("checks = %#v, want empty array", doc["checks"])
	}
	if doc["ok"] != true {
		t.Errorf("nothing checked means nothing failed: ok = %v", doc["ok"])
	}
}

func TestRenderJSONEscapesAndStatusValues(t *testing.T) {
	var buf bytes.Buffer
	res := []check.Result{
		{ID: "a", Status: check.StatusBroken, Detail: "quote \" backslash \\ <tag> \u2028 tab\t"},
		{ID: "b", Status: check.StatusTimedOut},
		{ID: "c", Status: check.StatusNotChecked},
	}
	if err := RenderJSON(&buf, res, "dev"); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Checks []struct {
			ID, Status, Detail string
		}
	}
	// Decoding into capitalised fields works because encoding/json matches case-insensitively.
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, buf.String())
	}
	want := map[string]string{"a": "broken", "b": "timed_out", "c": "not_checked"}
	for _, c := range doc.Checks {
		if want[c.ID] != c.Status {
			t.Errorf("%s status %q, want %q", c.ID, c.Status, want[c.ID])
		}
	}
	if doc.Checks[0].Detail != "quote \" backslash \\ <tag> \u2028 tab\t" {
		t.Errorf("detail did not round-trip: %q", doc.Checks[0].Detail)
	}
}
