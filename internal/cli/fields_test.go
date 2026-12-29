package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

type recordedRequest struct {
	Method, Path, Fields string
	Body                 map[string]any
}

// fieldsStub mimics the API's field selection over a single resource.
func fieldsStub(t *testing.T, resource map[string]any, seen *[]recordedRequest) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/api/v3")
		fields := r.URL.Query().Get("fields")
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(b, &body)
		*seen = append(*seen, recordedRequest{r.Method, path, fields, body})

		out := resource
		if fields != "" {
			out = map[string]any{}
			for _, f := range strings.Split(fields, ",") {
				out[f] = resource[f]
			}
		}
		switch {
		case r.Method == http.MethodPost:
			writeJSON(w, 201, out)
		case r.Method == http.MethodGet && strings.Count(path, "/") == 2:
			writeJSON(w, 200, map[string]any{"count": 1, "next": nil, "previous": nil, "results": []any{out}})
		default:
			writeJSON(w, 200, out)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

var fieldsGoal = map[string]any{
	"id": "gl_1", "name": "Buy milk", "space_id": "spc_1", "bucket_id": nil,
	"date": "2026-12-29", "checked": false, "bucket_sequence_no": 1234567,
}

func TestFieldsSelectsOutput(t *testing.T) {
	const fields = "name, bucket_id,bucket_sequence_no,date,name"
	tests := []struct{ format, list, get string }{
		{
			"--csv",
			"NAME,BUCKET_ID,BUCKET_SEQUENCE_NO,DATE\nBuy milk,,1234567,2026-12-29\n",
			"NAME,BUCKET_ID,BUCKET_SEQUENCE_NO,DATE\nBuy milk,,1234567,2026-12-29\n",
		},
		{
			"--yaml",
			"pageInfo:\n  count: 1\n  hasMore: false\nitems:\n  - bucket_id: null\n    bucket_sequence_no: 1234567\n    date: \"2026-12-29\"\n    name: Buy milk\n",
			"bucket_id: null\nbucket_sequence_no: 1234567\ndate: \"2026-12-29\"\nname: Buy milk\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.format, func(t *testing.T) {
			var seen []recordedRequest
			srv := fieldsStub(t, fieldsGoal, &seen)
			for _, c := range []struct {
				args []string
				want string
			}{{[]string{"goals", "list"}, tc.list}, {[]string{"goals", "get", "gl_1"}, tc.get}} {
				out, err := runAgainst(t, srv.URL, append(c.args, tc.format, "--fields", fields)...)
				if err != nil {
					t.Fatal(err)
				}
				if out != c.want {
					t.Errorf("%v\n got: %q\nwant: %q", c.args, out, c.want)
				}
			}
			for _, r := range seen {
				if r.Fields != "name,bucket_id,bucket_sequence_no,date" {
					t.Errorf("%s %s sent fields=%q", r.Method, r.Path, r.Fields)
				}
			}
		})
	}
}

// space_id is required in the schema, so the typed struct would print it as ""
// had the projection been skipped.
func TestFieldsJSONHasOnlySelectedKeys(t *testing.T) {
	var seen []recordedRequest
	srv := fieldsStub(t, fieldsGoal, &seen)
	out, err := runAgainst(t, srv.URL, "goals", "get", "gl_1", "--json", "--fields", "id")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if want := map[string]any{"id": "gl_1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// Name lookups need id and name whatever the user asked to see.
func TestFieldsDoesNotLeakIntoLookups(t *testing.T) {
	var seen []recordedRequest
	srv := fieldsStub(t, fieldsGoal, &seen)
	if _, err := runAgainst(t, srv.URL, "done", "Buy milk", "--json", "--fields", "checked"); err != nil {
		t.Fatal(err)
	}
	for _, r := range seen {
		want := ""
		if r.Method == http.MethodPatch {
			want = "checked"
		}
		if r.Fields != want {
			t.Errorf("%s %s sent fields=%q, want %q", r.Method, r.Path, r.Fields, want)
		}
	}
	if last := seen[len(seen)-1]; last.Method != http.MethodPatch || last.Path != "/goals/gl_1/" {
		t.Errorf("last request = %+v, want a PATCH of gl_1", last)
	}
}

func TestInvalidFieldsNeverReachTheAPI(t *testing.T) {
	for value, want := range map[string]string{
		"id,nmae": `did you mean "name"`,
		"":        "no fields given",
		",":       "no fields given",
	} {
		var seen []recordedRequest
		srv := fieldsStub(t, fieldsGoal, &seen)
		_, err := runAgainst(t, srv.URL, "goals", "create", "X", "--fields", value)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("--fields %q: error = %v, want it to mention %q", value, err, want)
		}
		if len(seen) > 0 {
			t.Errorf("--fields %q still hit the API: %v", value, seen)
		}
	}
}

func TestResourceCommandsHaveFields(t *testing.T) {
	verbs := map[string]bool{
		"list": true, "get": true, "create": true, "update": true, "add": true,
		"done": true, "reopen": true, "me": true,
	}
	walkCommands(t, func(path string, c *cobra.Command) {
		if c.HasSubCommands() {
			return
		}
		has := c.Flags().Lookup("fields") != nil
		if want := verbs[c.Name()]; has != want {
			t.Errorf("%s: has --fields = %v, want %v", path, has, want)
		}
	})
}

func TestGoalsListByBoard(t *testing.T) {
	var seen []string
	srv := goalsQueryStub(t, &seen)
	if _, err := runAgainst(t, srv.URL, "goals", "list", "--board-id", "brd_1"); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || !strings.Contains(seen[0], "board_id=brd_1") {
		t.Errorf("queries = %v, want board_id=brd_1", seen)
	}
}

func TestPublicFlag(t *testing.T) {
	for _, resource := range []string{"goals", "boards"} {
		for _, tc := range []struct {
			args []string
			want map[string]any
		}{
			{[]string{"create", "X", "--public"}, map[string]any{"name": "X", "public": true}},
			{[]string{"create", "X"}, map[string]any{"name": "X"}},
			{[]string{"update", "id_1", "--public=false"}, map[string]any{"public": false}},
		} {
			var seen []recordedRequest
			srv := fieldsStub(t, fieldsGoal, &seen)
			if _, err := runAgainst(t, srv.URL, append([]string{resource}, tc.args...)...); err != nil {
				t.Fatal(err)
			}
			if len(seen) != 1 || !reflect.DeepEqual(seen[0].Body, tc.want) {
				t.Errorf("%s %v sent %v, want body %v", resource, tc.args, seen, tc.want)
			}
		}
	}
}

func TestMoveGoalToAnotherSpace(t *testing.T) {
	var seen []recordedRequest
	srv := fieldsStub(t, map[string]any{"id": "spc_2", "name": "Work", "space_id": "spc_2"}, &seen)
	if _, err := runAgainst(t, srv.URL, "goals", "update", "gl_1", "--space", "Work", "--bucket", "none"); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"space_id": "spc_2", "bucket_id": nil}
	if last := seen[len(seen)-1]; !reflect.DeepEqual(last.Body, want) {
		t.Errorf("PATCH body = %v, want %v", last.Body, want)
	}
}

func TestSpaceAndMembershipTables(t *testing.T) {
	for _, tc := range []struct {
		command  string
		resource map[string]any
		want     string
	}{
		{"spaces", map[string]any{
			"id": "spc_1", "name": "Work", "url": "https://x/", "new_events_count": 3,
			"level": map[string]any{"name": "Pro", "is_pro": true},
		}, "ID,NAME,URL,PLAN,NEW EVENTS\nspc_1,Work,https://x/,Pro,3\n"},
		{"memberships", map[string]any{
			"id": "m_1", "space_id": "spc_1", "user_id": "u_1", "role": "OWNER", "name": "Ann",
			"goals_counts": map[string]any{"done": 0, "not_done": 5},
		}, "ID,SPACE,USER,ROLE,NAME,NOT DONE,DONE\nm_1,spc_1,u_1,OWNER,Ann,5,0\n"},
	} {
		var seen []recordedRequest
		srv := fieldsStub(t, tc.resource, &seen)
		out, err := runAgainst(t, srv.URL, tc.command, "list", "--csv")
		if err != nil {
			t.Fatal(err)
		}
		if out != tc.want {
			t.Errorf("%s\n got: %q\nwant: %q", tc.command, out, tc.want)
		}
	}
}
