package env

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

type fakeSystem struct{ goos, goarch string }

func (f fakeSystem) GOOS() string   { return f.goos }
func (f fakeSystem) GOARCH() string { return f.goarch }

// The golden text is the draft contract for schema_version 1 (not frozen yet,
// see SchemaVersion). Change it together with the code on purpose.
const goldenJSON = `{
  "schema_version": 1,
  "command": "env",
  "tool_version": "1.2.3",
  "redacted": false,
  "ok": true,
  "os": {
    "name": "darwin",
    "arch_binary": "arm64"
  },
  "findings": []
}
`

func TestRenderJSONGolden(t *testing.T) {
	r := Collect(fakeSystem{"darwin", "arm64"}, "1.2.3")
	var buf bytes.Buffer
	if err := RenderJSON(&buf, r); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != goldenJSON {
		t.Errorf("JSON changed:\n%s\nwant:\n%s", got, goldenJSON)
	}
}

func TestCollectIsDeterministicPerSystem(t *testing.T) {
	for _, s := range []fakeSystem{{"windows", "amd64"}, {"windows", "arm64"}, {"linux", "amd64"}, {"linux", "arm64"}, {"darwin", "amd64"}, {"darwin", "arm64"}} {
		r := Collect(s, "v")
		if r.OS.Name != s.goos || r.OS.ArchBinary != s.goarch {
			t.Errorf("%v: got %+v", s, r.OS)
		}
		if r.SchemaVersion != SchemaVersion || r.Command != "env" || !r.OK {
			t.Errorf("%v: bad header %+v", s, r)
		}
		if r.Findings == nil {
			t.Errorf("%v: findings must be [] not null", s)
		}
	}
}

func TestRenderJSONIsValid(t *testing.T) {
	var buf bytes.Buffer
	if err := RenderJSON(&buf, Collect(Host{}, "dev")); err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(buf.Bytes(), &v); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
}

func TestRenderTextIsASCII(t *testing.T) {
	r := Collect(fakeSystem{"windows", "amd64"}, "v")
	r.Findings = []Finding{{Rule: "x", Severity: SeverityWarn, Message: "a message", Hint: "a hint"}}
	var buf bytes.Buffer
	if err := RenderText(&buf, r); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for i := 0; i < len(out); i++ {
		if out[i] > 126 || (out[i] < 32 && out[i] != '\n') {
			t.Fatalf("non-ASCII byte %#x in output:\n%s", out[i], out)
		}
	}
	for _, want := range []string{"hirad env", "windows", "amd64", "a message", "fix: a hint"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestRenderTextNoFindings(t *testing.T) {
	var buf bytes.Buffer
	if err := RenderText(&buf, Collect(fakeSystem{"linux", "arm64"}, "v")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "Findings: none") {
		t.Errorf("got:\n%s", buf.String())
	}
}
