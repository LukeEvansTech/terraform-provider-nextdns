package nextdns

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/matryer/is"
)

// newTestClient returns a client whose requests all go to handler.
func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)
	client, err := New(WithBaseURL(ts.URL), WithAPIKey("test-key"))
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// Every call that changes a profile, with the exact request it must send. A
// wrong path or body here would change or clear the wrong part of a profile.
func TestWritesSendTheRightRequest(t *testing.T) {
	const profile = "/profiles/abc123"
	ctx := context.Background()

	for _, tc := range []struct {
		name   string
		call   func(*Client) error
		method string
		path   string
		body   string
	}{
		{"create profile", func(c *Client) error {
			id, err := c.Profiles.Create(ctx, &CreateProfileRequest{Name: "Home"})
			if err == nil && id != "new1" {
				return errors.New("got id " + id)
			}
			return err
		}, "POST", "/profiles", `{"name":"Home"}`},
		{"update profile", func(c *Client) error {
			return c.Profiles.Update(ctx, &UpdateProfileRequest{ProfileID: "abc123", Profile: &Profile{Name: "Shed"}})
		}, "PATCH", profile, `{"name":"Shed"}`},
		{"delete profile", func(c *Client) error {
			return c.Profiles.Delete(ctx, &DeleteProfileRequest{ProfileID: "abc123"})
		}, "DELETE", profile, ""},
		{"create rewrite", func(c *Client) error {
			id, err := c.Rewrites.Create(ctx, &CreateRewritesRequest{ProfileID: "abc123", Rewrites: &Rewrites{Name: "nas.example", Content: "192.0.2.1"}})
			if err == nil && id != "new1" {
				return errors.New("got id " + id)
			}
			return err
		}, "POST", profile + "/rewrites", `{"name":"nas.example","content":"192.0.2.1"}`},
		{"delete rewrite", func(c *Client) error {
			return c.Rewrites.Delete(ctx, &DeleteRewritesRequest{ProfileID: "abc123", ID: "rw1"})
		}, "DELETE", profile + "/rewrites/rw1", ""},
		{"replace denylist", func(c *Client) error {
			return c.Denylist.Create(ctx, &CreateDenylistRequest{ProfileID: "abc123", Denylist: []*Denylist{{ID: "a.example", Active: true}}})
		}, "PUT", profile + "/denylist", `[{"id":"a.example","active":true}]`},
		{"update denylist entry", func(c *Client) error {
			return c.Denylist.Update(ctx, &UpdateDenylistRequest{ProfileID: "abc123", ID: "a.example", Denylist: &Denylist{}})
		}, "PATCH", profile + "/denylist/a.example", `{"active":false}`},
		{"replace allowlist", func(c *Client) error {
			return c.Allowlist.Create(ctx, &CreateAllowlistRequest{ProfileID: "abc123", Allowlist: []*Allowlist{{ID: "a.example", Active: true}}})
		}, "PUT", profile + "/allowlist", `[{"id":"a.example","active":true}]`},
		{"replace blocklists", func(c *Client) error {
			return c.PrivacyBlocklists.Create(ctx, &CreatePrivacyBlocklistsRequest{ProfileID: "abc123", PrivacyBlocklists: []*PrivacyBlocklists{{ID: "oisd"}}})
		}, "PUT", profile + "/privacy/blocklists", `[{"id":"oisd"}]`},
		{"replace natives", func(c *Client) error {
			return c.PrivacyNatives.Create(ctx, &CreatePrivacyNativesRequest{ProfileID: "abc123", PrivacyNatives: []*PrivacyNatives{{ID: "apple"}}})
		}, "PUT", profile + "/privacy/natives", `[{"id":"apple"}]`},
		{"replace TLDs", func(c *Client) error {
			return c.SecurityTlds.Create(ctx, &CreateSecurityTldsRequest{ProfileID: "abc123", SecurityTlds: []*SecurityTlds{{ID: "zip"}}})
		}, "PUT", profile + "/security/tlds", `[{"id":"zip"}]`},
		{"replace services", func(c *Client) error {
			return c.ParentalControlServices.Create(ctx, &CreateParentalControlServicesRequest{ProfileID: "abc123", ParentalControlServices: []*ParentalControlServices{{ID: "tiktok", Active: true}}})
		}, "PUT", profile + "/parentalControl/services", `[{"id":"tiktok","active":true,"recreation":false}]`},
		{"replace categories", func(c *Client) error {
			return c.ParentalControlCategories.Create(ctx, &CreateParentalControlCategoriesRequest{ProfileID: "abc123", ParentalControlCategories: []*ParentalControlCategories{{ID: "gambling", Active: true}}})
		}, "PUT", profile + "/parentalControl/categories", `[{"id":"gambling","active":true,"recreation":false}]`},
		{"update logs", func(c *Client) error {
			return c.SettingsLogs.Update(ctx, &UpdateSettingsLogsRequest{ProfileID: "abc123", SettingsLogs: &SettingsLogs{Location: "eu"}})
		}, "PATCH", profile + "/settings/logs", `{"enabled":false,"location":"eu"}`},
		{"update block page", func(c *Client) error {
			return c.SettingsBlockPage.Update(ctx, &UpdateSettingsBlockPageRequest{ProfileID: "abc123", SettingsBlockPage: &SettingsBlockPage{Enabled: true}})
		}, "PATCH", profile + "/settings/blockPage", `{"enabled":true}`},
		{"update performance", func(c *Client) error {
			return c.SettingsPerformance.Update(ctx, &UpdateSettingsPerformanceRequest{ProfileID: "abc123", SettingsPerformance: &SettingsPerformance{Ecs: true}})
		}, "PATCH", profile + "/settings/performance", `{"ecs":true,"cacheBoost":false,"cnameFlattening":false}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := is.New(t)
			calls := 0
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				body, err := io.ReadAll(r.Body)
				c.NoErr(err)
				c.Equal(r.Method, tc.method)
				c.Equal(r.URL.Path, tc.path)
				if tc.body == "" {
					c.Equal(string(body), "")
				} else {
					c.Equal(string(body), tc.body+"\n")
				}
				c.Equal(r.Header.Values("X-Api-Key"), []string{"test-key"})
				if r.Method == http.MethodPost {
					_, _ = w.Write([]byte(`{"data":{"id":"new1"}}`))
					return
				}
				w.WriteHeader(http.StatusNoContent)
			})

			c.NoErr(tc.call(client))
			c.Equal(calls, 1)
		})
	}
}

func TestReadsDecodeTheData(t *testing.T) {
	c := is.New(t)
	ctx := context.Background()
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, ok := map[string]string{
			"/profiles":                 `[{"id":"abc123","name":"Home"}]`,
			"/profiles/abc123":          `{"name":"Home","rewrites":[{"id":"rw1"}]}`,
			"/profiles/abc123/rewrites": `[{"id":"rw1","name":"nas.example","type":"A","content":"192.0.2.1"}]`,
		}[r.URL.Path]
		c.True(ok)
		_, _ = w.Write([]byte(`{"data":` + body + `}`))
	})

	profiles, err := client.Profiles.List(ctx, &ListProfileRequest{})
	c.NoErr(err)
	c.Equal(profiles, []*Profiles{{ID: "abc123", Name: "Home"}})

	profile, err := client.Profiles.Get(ctx, &GetProfileRequest{ProfileID: "abc123"})
	c.NoErr(err)
	c.Equal(profile.Name, "Home")
	c.Equal(profile.Rewrites[0].ID, "rw1")

	rewrites, err := client.Rewrites.List(ctx, &ListRewritesRequest{ProfileID: "abc123"})
	c.NoErr(err)
	c.Equal(rewrites, []*Rewrites{{ID: "rw1", Name: "nas.example", Type: "A", Content: "192.0.2.1"}})
}

func TestFailedResponses(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		body    string
		errType ErrorType
		message string
	}{
		{"forbidden", 403, `{"errors":[{"code":"unauthorized"}]}`, ErrorTypeAuthentication, "response error received (authentication): unauthorized"},
		{"not found", 404, `{"errors":[{"code":"notFound"}]}`, ErrorTypeNotFound, "response error received (not_found): notFound"},
		{"invalid", 400, `{"errors":[{"code":"invalid","detail":"bad name"}]}`, ErrorTypeRequest, "response error received (request): bad name (invalid)"},
		{"server error", 502, `<html>Bad gateway</html>`, ErrorTypeServiceError, "internal service error received"},
		{"error that is not JSON", 429, `slow down`, ErrorTypeMalformed, "malformed error response body received"},
		{"error without a code", 400, `{}`, ErrorTypeRequest, "response error received"},
		{"error sent as 200", 200, `{"errors":[{"code":"duplicate"}]}`, ErrorTypeRequest, "response error received (request): duplicate"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := is.New(t)
			client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})

			err := client.Profiles.Delete(context.Background(), &DeleteProfileRequest{ProfileID: "abc123"})

			var apiErr *Error
			c.True(errors.As(err, &apiErr))
			c.Equal(apiErr.Type, tc.errType)
			c.Equal(err.Error(), "error making a request to delete the profile: "+tc.message)
		})
	}
}

func TestEmptyAPIKeyIsRefused(t *testing.T) {
	c := is.New(t)
	_, err := New(WithAPIKey(""))
	c.True(errors.Is(err, ErrEmptyAPIToken))
}
