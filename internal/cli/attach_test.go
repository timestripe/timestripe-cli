package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAttachJSON(t *testing.T) {
	const data = "binary\x00\xff"
	const before = "[old](https://example.org/old)"
	const link = "https://example.org/file(1)?a=1&b=2"
	for _, tc := range []struct {
		resource, name, media, prefix string
		stdin                         bool
	}{
		{"comments", "image.png", "image/png", "!", true},
		{"goals", "report.pdf", "application/pdf", "", false},
	} {
		t.Run(tc.resource, func(t *testing.T) {
			path := "/api/v3/" + tc.resource + "/item/"
			desc := before
			var requests []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests = append(requests, r.Method)
				if r.Header.Get("Authorization") != "Bearer test-token" || r.Header.Get("Cookie") != "" {
					t.Error("expected bearer authentication only")
				}
				switch r.Method + " " + r.URL.Path {
				case "GET " + path:
					writeJSON(w, 200, map[string]string{"description": desc, "url": "https://example.org/item"})
				case "POST " + path + "attachments/":
					f, h, err := r.FormFile("file")
					if err != nil {
						t.Error(err)
						w.WriteHeader(400)
						return
					}
					defer f.Close()
					b, err := io.ReadAll(f)
					if err != nil || string(b) != data || h.Filename != tc.name || h.Header.Get("Content-Type") != tc.media {
						t.Errorf("unexpected file %v %q %v", h, b, err)
					}
					desc += "\n\n" + tc.prefix + "[" + tc.name + "](" + link + ")"
					w.WriteHeader(201)
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			t.Setenv("TIMESTRIPE_BACKEND", srv.URL)
			t.Setenv("TIMESTRIPE_TOKEN", "test-token")
			root := newRootCmd()
			var out bytes.Buffer
			root.SetOut(&out)
			args := []string{tc.resource, "attach", "item", "--json"}
			if tc.stdin {
				root.SetIn(strings.NewReader(data))
				args = append(args, "-", "--filename", tc.name)
			} else {
				file := filepath.Join(t.TempDir(), tc.name)
				if err := os.WriteFile(file, []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
				args = append(args, file)
			}
			root.SetArgs(args)
			if err := root.Execute(); err != nil {
				t.Fatal(err)
			}
			var result map[string]string
			if err := json.Unmarshal(out.Bytes(), &result); err != nil || result["url"] != link || len(result) != 1 {
				t.Fatalf("unexpected output %q", out.String())
			}
			if strings.Join(requests, ",") != "GET,POST,GET" {
				t.Fatal(requests)
			}
		})
	}
}

func TestAttachRequests(t *testing.T) {
	for _, tc := range []struct {
		name     string
		statuses []int
		wantErr  string
		flags    []string
	}{
		{"plain", []int{201}, "", nil},
		{"read denied", []int{403}, "before upload", []string{"--json"}},
		{"write denied", []int{200, 403}, "403", []string{"--json"}},
		{"readback denied", []int{200, 201, 403}, "file attached", []string{"--json"}},
		{"unchanged", []int{200, 201, 200}, "avoid duplicates", []string{"--json"}},
		{"unsafe filename", nil, "filename", []string{"--filename", "../unsafe.png"}},
		{"header injection", nil, "filename", []string{"--filename", "bad\r\nname"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if n >= len(tc.statuses) {
					t.Error("unexpected request")
					w.WriteHeader(500)
					return
				}
				code := tc.statuses[n]
				n++
				if code == 201 && r.Method != "POST" {
					t.Error("expected POST")
				}
				writeJSON(w, code, map[string]string{"description": "[old](https://example.org/old)"})
			}))
			defer srv.Close()
			out, err := runAgainst(t, srv.URL, append([]string{"comments", "attach", "item", "-"}, tc.flags...)...)
			if n != len(tc.statuses) {
				t.Errorf("got %d requests", n)
			}
			if tc.wantErr == "" {
				if err != nil || out != "Attached - to comment item\n" {
					t.Fatalf("%q %v", out, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantErr) || out != "" {
				t.Fatalf("%q %v", out, err)
			}
		})
	}
}

func TestAppendedURLRejectsAmbiguousOrUnsafeResults(t *testing.T) {
	for _, after := range []string{
		"changed [file](https://example.org/a)",
		"old [a](https://example.org/a)[b](https://example.org/b)",
		"old ![](http://example.org/a)",
		"old ![](file:///tmp/a)",
		"old ![](https://user@example.org/a)",
		"old ![](https:///a)",
		"old ![](https://example.org/a b)",
		"old ![](https://example.org/a))",
	} {
		if got, err := appendedURL("old", after); err == nil {
			t.Errorf("accepted %q from %q", got, after)
		}
	}
}
