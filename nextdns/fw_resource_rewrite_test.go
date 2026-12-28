package nextdns

import (
	"reflect"
	"testing"

	"github.com/LukeEvansTech/terraform-provider-nextdns/internal/nextdns"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Call Create directly so a refresh or destroy cannot change the rows under test.
func createTestRewrites(t *testing.T, f *fakeAPI, entries ...[2]string) resource.CreateResponse {
	t.Helper()
	ctx := t.Context()
	client, err := nextdns.New(nextdns.WithBaseURL(f.Server.URL+"/"), nextdns.WithAPIKey("test-key"))
	if err != nil {
		t.Fatal(err)
	}
	r := &rewriteResource{client: client}
	var schema resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schema)
	model := rewriteModel{ID: types.StringUnknown(), ProfileID: types.StringValue("abc123")}
	for _, e := range entries {
		model.Rewrite = append(model.Rewrite, rewriteEntryModel{
			Domain:  types.StringValue(e[0]),
			Address: types.StringValue(e[1]),
		})
	}
	plan := tfsdk.Plan{Schema: schema.Schema}
	if diags := plan.Set(ctx, &model); diags.HasError() {
		t.Fatal(diags)
	}
	resp := resource.CreateResponse{State: tfsdk.State{Schema: schema.Schema, Raw: plan.Raw}}
	r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)
	return resp
}

func TestRewrite_CreateRetryKeepsExisting(t *testing.T) {
	f := newFakeAPI(t)
	f.seed("abc123", "rewrites", `[
		{"id":"keep","name":"host.example","content":"192.0.2.1"},
		{"id":"other","name":"other.example","content":"192.0.2.2"}
	]`)
	before := f.list("abc123", "rewrites")
	keep := [2]string{"host.example", "192.0.2.1"}
	missing := [2]string{"host.example", "192.0.2.2"}

	f.breakRequest("POST /profiles/abc123/rewrites")
	resp := createTestRewrites(t, f, keep, missing)
	if errs := resp.Diagnostics.Errors(); len(errs) != 1 || errs[0].Summary() != "Error creating rewrite" {
		t.Fatalf("expected failed create, got %v", resp.Diagnostics)
	}
	if live := f.list("abc123", "rewrites"); !reflect.DeepEqual(live, before) {
		t.Fatalf("failed create changed existing rewrites: %v", live)
	}

	f.breakRequest("")
	resp = createTestRewrites(t, f, keep, missing)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	if dels := f.requests("DELETE", ""); len(dels) != 0 {
		t.Fatalf("unexpected deletes: %v", dels)
	}
	posts := f.requests("POST", "/rewrites")
	if len(posts) != 2 {
		t.Fatalf("expected one failed POST and one retry, got %v", posts)
	}
	for _, post := range posts {
		if post.Body["name"] != missing[0] || post.Body["content"] != missing[1] {
			t.Fatalf("attempted to create the wrong rewrite: %v", post.Body)
		}
	}
	if live := f.list("abc123", "rewrites"); len(live) != 3 || !reflect.DeepEqual(live[:2], before) {
		t.Fatalf("expected the original rows and one addition, got %v", live)
	}
	var state rewriteModel
	if diags := resp.State.Get(t.Context(), &state); diags.HasError() {
		t.Fatal(diags)
	}
	if state.ID.ValueString() != "abc123" || len(state.Rewrite) != 2 {
		t.Fatalf("expected only the declared rewrites in state, got %+v", state)
	}
}

func TestRewrite_CreateRemovesOnlyDeclaredDuplicates(t *testing.T) {
	f := newFakeAPI(t)
	f.seed("abc123", "rewrites", `[
		{"id":"keep","name":"host.example","content":"192.0.2.1"},
		{"id":"extra","name":"host.example","content":"192.0.2.1"},
		{"id":"other1","name":"host.example","content":"192.0.2.2"},
		{"id":"other2","name":"host.example","content":"192.0.2.2"}
	]`)
	resp := createTestRewrites(t, f, [2]string{"host.example", "192.0.2.1"})
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	if dels := f.requests("DELETE", ""); len(dels) != 1 || dels[0].Path != "/profiles/abc123/rewrites/extra" {
		t.Fatalf("expected to delete only the extra copy, got %v", dels)
	}
	if posts := f.requests("POST", "/rewrites"); len(posts) != 0 {
		t.Fatalf("unexpected creates: %v", posts)
	}
}

func TestRewrite_CreateRetriesCleanupAfterMissingRewriteSucceeds(t *testing.T) {
	f := newFakeAPI(t)
	f.seed("abc123", "rewrites", `[
		{"id":"keep","name":"host.example","content":"192.0.2.1"},
		{"id":"extra","name":"host.example","content":"192.0.2.1"}
	]`)
	keep := [2]string{"host.example", "192.0.2.1"}
	missing := [2]string{"new.example", "192.0.2.2"}

	f.breakRequest("POST /profiles/abc123/rewrites")
	resp := createTestRewrites(t, f, keep, missing)
	if !resp.Diagnostics.HasError() || len(f.requests("DELETE", "")) != 0 {
		t.Fatal("expected the failed POST to stop duplicate cleanup")
	}

	f.breakRequest("DELETE /profiles/abc123/rewrites/extra")
	resp = createTestRewrites(t, f, keep, missing)
	if !resp.Diagnostics.HasError() || len(f.list("abc123", "rewrites")) != 3 {
		t.Fatal("expected the missing mapping to exist before failed cleanup")
	}

	f.breakRequest("")
	resp = createTestRewrites(t, f, keep, missing)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	if posts := f.requests("POST", "/rewrites"); len(posts) != 2 {
		t.Fatalf("expected only the failed POST and its retry, got %v", posts)
	}
	if live := f.list("abc123", "rewrites"); len(live) != 2 {
		t.Fatalf("expected two mappings after cleanup, got %v", live)
	}
}
