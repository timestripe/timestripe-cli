package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type upload struct {
	Method, Path string
	Fields       map[string]string
	Files        map[string][]string
}

// uploadStub records multipart requests and fails the failAt-th one (1-based).
func uploadStub(t *testing.T, failAt int, seen *[]upload) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("%s %s: %v", r.Method, r.URL.Path, err)
			return
		}
		u := upload{r.Method, strings.TrimPrefix(r.URL.Path, "/api/v3"), map[string]string{}, map[string][]string{}}
		for k, v := range r.MultipartForm.Value {
			u.Fields[k] = v[0]
		}
		for k, v := range r.MultipartForm.File {
			for _, h := range v {
				f, _ := h.Open()
				b, _ := io.ReadAll(f)
				u.Files[k] = append(u.Files[k], h.Filename+":"+string(b))
			}
		}
		*seen = append(*seen, u)
		switch {
		case len(*seen) == failAt:
			writeJSON(w, 400, map[string]any{"file": []string{"Too large."}})
		case r.Method == http.MethodPatch:
			writeJSON(w, 200, map[string]any{"id": "gl_1"})
		default:
			writeJSON(w, 201, map[string]any{"id": "gl_1"})
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func tempFiles(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("data-"+n), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestAttachSeveralFiles(t *testing.T) {
	dir := tempFiles(t, "a.png", "b.pdf")
	a, b := filepath.Join(dir, "a.png"), filepath.Join(dir, "b.pdf")
	for _, resource := range []string{"goals", "comments"} {
		var seen []upload
		srv := uploadStub(t, 0, &seen)
		if _, err := runAgainst(t, srv.URL, resource, "attach", "x_1", a, b); err != nil {
			t.Fatal(err)
		}
		if len(seen) != 2 || seen[0].Files["file"][0] != "a.png:data-a.png" || seen[1].Files["file"][0] != "b.pdf:data-b.pdf" {
			t.Errorf("%s uploads = %v", resource, seen)
		}
	}

	var seen []upload
	srv := uploadStub(t, 2, &seen)
	out, err := runAgainst(t, srv.URL, "goals", "attach", "x_1", a, b, a)
	if err == nil || !strings.Contains(err.Error(), "1 of 3 files attached") {
		t.Errorf("error = %v", err)
	}
	if len(seen) != 2 || strings.Count(out, "Attached") != 1 {
		t.Errorf("did not stop at the failure: %d requests, output %q", len(seen), out)
	}

	seen = nil
	srv = uploadStub(t, 0, &seen)
	if _, err := runAgainst(t, srv.URL, "goals", "attach", "x_1", a, filepath.Join(dir, "missing")); err == nil || len(seen) > 0 {
		t.Errorf("missing file: err = %v, %d uploads, want an error and none", err, len(seen))
	}
}

func TestCreateGoalWithAttachments(t *testing.T) {
	dir := tempFiles(t, "my photo (1).png", "notes.pdf", "map.png")
	var seen []upload
	srv := uploadStub(t, 0, &seen)
	_, err := runAgainst(t, srv.URL, "add", "Trip", "--public", "--color", "none", "--horizon-sequence-no", "1234567",
		"--description", "Route ![](attachment:map.png) end",
		"--attach", filepath.Join(dir, "map.png"),
		"--attach", filepath.Join(dir, "my photo (1).png"),
		"--attach", filepath.Join(dir, "notes.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	want := []upload{{
		"POST", "/goals/",
		map[string]string{
			"name": "Trip", "public": "true", "color": "", "horizon_sequence_no": "1234567",
			"description": "Route ![](attachment:map.png) end\n\n![](attachment:my%20photo%20%281%29.png)\n\n[file](attachment:notes.pdf)",
		},
		map[string][]string{"attachments": {
			"map.png:data-map.png",
			"my photo (1).png:data-my photo (1).png",
			"notes.pdf:data-notes.pdf",
		}},
	}}
	if !reflect.DeepEqual(seen, want) {
		t.Errorf("\n got %v\nwant %v", seen, want)
	}
}

func TestCreateCommentWithAttachments(t *testing.T) {
	dir := tempFiles(t, "a.png", "b.pdf")
	var seen []upload
	srv := uploadStub(t, 0, &seen)
	if _, err := runAgainst(t, srv.URL, "comments", "create", "See:",
		"--attach", filepath.Join(dir, "a.png"), "--attach", filepath.Join(dir, "b.pdf")); err != nil {
		t.Fatal(err)
	}
	want := []upload{{
		"POST", "/comments/",
		map[string]string{"description": "See:\n\n![](attachment:a.png)\n\n[file](attachment:b.pdf)"},
		map[string][]string{"attachments": {"a.png:data-a.png", "b.pdf:data-b.pdf"}},
	}}
	if !reflect.DeepEqual(seen, want) {
		t.Errorf("\n got %v\nwant %v", seen, want)
	}
}

func TestUpdateWithAttachments(t *testing.T) {
	file := filepath.Join(tempFiles(t, "a.png"), "a.png")
	for _, resource := range []string{"goals", "comments"} {
		var seen []upload
		srv := uploadStub(t, 0, &seen)
		_, err := runAgainst(t, srv.URL, resource, "update", "x_1", "--attach", file)
		if err == nil || !strings.Contains(err.Error(), resource+" attach") || len(seen) > 0 {
			t.Errorf("%s without --description: err = %v, %d requests", resource, err, len(seen))
		}
		if _, err := runAgainst(t, srv.URL, resource, "update", "x_1", "--attach", file, "--description", ""); err != nil {
			t.Fatal(err)
		}
		if len(seen) != 1 || seen[0].Method != "PATCH" || seen[0].Fields["description"] != "![](attachment:a.png)" {
			t.Errorf("%s uploads = %v", resource, seen)
		}
	}
}

func TestPlaceAttachmentsKeepsExistingReferences(t *testing.T) {
	for _, tc := range []struct{ file, description string }{
		{"a.png", "![](attachment:a.png)"},
		{"a.png", `![x](attachment:a.png "title")`},
		{"my photo (1).png", "![](<attachment:my photo (1).png>)"},
		{"my photo (1).png", "![](attachment:my%20photo%20(1).png)"},
		{"100%.pdf", "[file](attachment:100%.pdf)"},
	} {
		if got := placeAttachments(tc.description, []string{tc.file}); got != tc.description {
			t.Errorf("%q was changed to %q", tc.description, got)
		}
	}
	if got := placeAttachments("![](attachment:a.png)", []string{"a.pn"}); !strings.HasSuffix(got, "[file](attachment:a.pn)") {
		t.Errorf("a partial name match counted as a reference: %q", got)
	}
}

func TestUnusableAttachmentsUploadNothing(t *testing.T) {
	a, b := filepath.Join(tempFiles(t, "x.png"), "x.png"), filepath.Join(tempFiles(t, "x.png"), "x.png")
	for want, paths := range map[string][]string{"same file name": {a, b}, "not a readable file": {a, "missing.png"}} {
		var seen []upload
		srv := uploadStub(t, 0, &seen)
		_, err := runAgainst(t, srv.URL, "add", "X", "--attach", paths[0], "--attach", paths[1])
		if err == nil || !strings.Contains(err.Error(), want) || len(seen) > 0 {
			t.Errorf("%v: err = %v, %d requests", paths, err, len(seen))
		}
	}
}

func TestAttachStdinFilename(t *testing.T) {
	a := filepath.Join(tempFiles(t, "a.png"), "a.png")
	for _, resource := range []string{"goals", "comments"} {
		for _, tc := range []struct {
			args []string
			want []string
		}{
			{[]string{"-"}, []string{"stdin:"}},
			{[]string{"-", "--filename", "my report.pdf"}, []string{"my report.pdf:"}},
			{[]string{a, "-", "--filename", "b.pdf"}, []string{"a.png:data-a.png", "b.pdf:"}},
		} {
			var seen []upload
			srv := uploadStub(t, 0, &seen)
			if _, err := runAgainst(t, srv.URL, append([]string{resource, "attach", "x_1"}, tc.args...)...); err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, u := range seen {
				got = append(got, u.Files["file"]...)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("%s %v uploaded %v, want %v", resource, tc.args, got, tc.want)
			}
		}
	}

	for _, args := range [][]string{
		{a, "--filename", "b.png"},
		{"-", "--filename", ""},
		{"-", "--filename", "../b.png"},
		{"-", "--filename", `dir\b.png`},
		{"-", "--filename", "b\r\n.png"},
	} {
		var seen []upload
		srv := uploadStub(t, 0, &seen)
		_, err := runAgainst(t, srv.URL, append([]string{"goals", "attach", "x_1"}, args...)...)
		if err == nil || !strings.Contains(err.Error(), "--filename") || len(seen) > 0 {
			t.Errorf("%q: err = %v, %d requests", args, err, len(seen))
		}
	}
}
