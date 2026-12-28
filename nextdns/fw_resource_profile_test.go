package nextdns

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LukeEvansTech/terraform-provider-nextdns/internal/nextdns"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func profileWithResponse(t *testing.T, method string, status int, body string) *profileResource {
	t.Helper()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != method {
			t.Errorf("got %s, want %s", r.Method, method)
		}
		w.WriteHeader(status)
		if body != "" {
			_, _ = w.Write([]byte(body))
		}
	}))
	t.Cleanup(func() {
		server.Close()
		if n := calls.Load(); n != 1 {
			t.Errorf("got %d requests, want one", n)
		}
	})
	client, err := nextdns.New(nextdns.WithBaseURL(server.URL+"/"), nextdns.WithAPIKey("test-key"))
	if err != nil {
		t.Fatal(err)
	}
	return &profileResource{client: client}
}

func TestProfile_ReadResponse(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		body     string
		wantName string
	}{
		{"no content", 204, "", ""},
		{"missing data", 200, `{}`, ""},
		{"null data", 200, `{"data":null}`, ""},
		{"named errors", 200, `{"data":{"name":"errors"}}`, "errors"},
		{"null errors", 200, `{"data":{"name":"new"},"errors":null}`, "new"},
		{"empty errors", 200, `{"data":{"name":"new"},"errors":[]}`, "new"},
		{"nested errors", 200, `{"data":{"name":"new","errors":[{"code":"ignored"}]}}`, "new"},
		{"duplicate", 200, `{"errors":[{"code":"duplicate"}],"data":{"name":"new"}}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			r := profileWithResponse(t, http.MethodGet, tc.status, tc.body)
			var schema resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &schema)
			prior := profileModel{ID: types.StringValue("abc123"), ProfileID: types.StringValue("abc123"), Name: types.StringValue("old")}
			state := tfsdk.State{Schema: schema.Schema}
			if diags := state.Set(ctx, &prior); diags.HasError() {
				t.Fatal(diags)
			}
			resp := resource.ReadResponse{State: state}
			r.Read(ctx, resource.ReadRequest{State: state}, &resp)
			if tc.wantName == "" {
				if !resp.Diagnostics.HasError() || !state.Raw.Equal(resp.State.Raw) {
					t.Fatalf("expected a diagnostic and unchanged state, got %+v", resp)
				}
				return
			}
			if resp.Diagnostics.HasError() {
				t.Fatal(resp.Diagnostics)
			}
			var got profileModel
			if diags := resp.State.Get(ctx, &got); diags.HasError() {
				t.Fatal(diags)
			}
			if got.Name.ValueString() != tc.wantName || !got.ProfileID.Equal(prior.ProfileID) || !got.ID.Equal(prior.ID) {
				t.Fatalf("unexpected profile: %+v", got)
			}
		})
	}
}

func TestProfile_CreateResponse(t *testing.T) {
	for _, tc := range []struct {
		name      string
		status    int
		body      string
		reconcile bool
	}{
		{"no content", 204, "", true},
		{"empty body", 201, "", true},
		{"null body", 200, "null", true},
		{"truncated", 201, `{"data":`, true},
		{"missing data", 200, `{}`, true},
		{"null data", 200, `{"data":null}`, true},
		{"missing ID", 200, `{"data":{}}`, true},
		{"blank ID", 201, `{"data":{"id":"  "}}`, true},
		{"numeric ID", 201, `{"data":{"id":123}}`, true},
		{"duplicate", 200, `{"errors":[{"code":"duplicate"}]}`, false},
		{"rejected", 400, `{"errors":[{"code":"invalid"}]}`, false},
		{"malformed rejection", 400, "invalid request", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			r := profileWithResponse(t, http.MethodPost, tc.status, tc.body)
			var schema resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &schema)
			plan := tfsdk.Plan{Schema: schema.Schema}
			model := profileModel{ID: types.StringUnknown(), ProfileID: types.StringUnknown(), Name: types.StringValue("new")}
			if diags := plan.Set(ctx, &model); diags.HasError() {
				t.Fatal(diags)
			}
			resp := resource.CreateResponse{State: tfsdk.State{Schema: schema.Schema, Raw: plan.Raw}}
			r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)
			errs := resp.Diagnostics.Errors()
			if len(errs) != 1 || !resp.State.Raw.Equal(plan.Raw) {
				t.Fatalf("expected a diagnostic without recording an ID, got %+v", resp)
			}
			if strings.Contains(errs[0].Detail(), "before retrying") != tc.reconcile {
				t.Fatalf("unexpected recovery guidance: %s", errs[0].Detail())
			}
		})
	}
}
