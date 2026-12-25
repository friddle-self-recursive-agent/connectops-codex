package codex

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
)

const fixtureAccount = `{"apiKey":"fixture-key","baseUrl":"https://model.example.test/v1"}`

func mustURL(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil {
		panic(err)
	}
	return u
}

func TestAPIAccountNeverAliasesALoginFile(t *testing.T) {
	for _, login := range []string{
		`{"tokens":{"access_token":"fixture"},"OPENAI_API_KEY":null}`,
		`{"OPENAI_API_KEY":"fixture-key","tokens":null}`,
		`{"OPENAI_API_KEY":{"configured":true}}`,
		``, `{}`, `{"apiKey":"  ","baseUrl":"https://model.example.test/v1"}`,
	} {
		if _, ok := apiAccountOf(json.RawMessage(login)); ok {
			t.Fatalf("login file %s read as an API key account", login)
		}
	}
	account, ok := apiAccountOf(json.RawMessage(fixtureAccount))
	if !ok || account.APIKey != "fixture-key" || account.BaseURL != "https://model.example.test/v1" {
		t.Fatalf("API key account not recognized: %+v %v", account, ok)
	}
}

func TestAPIAccountRequiresATrustedHTTPEndpoint(t *testing.T) {
	for _, auth := range []string{
		`{"apiKey":"fixture-key","baseUrl":"http://model.example.test/v1"}`,
		`{"apiKey":"fixture-key","baseUrl":"https://user:pass@model.example.test/v1"}`,
		`{"apiKey":"fixture-key","baseUrl":"https://model.example.test/v1?route=1"}`,
		`{"apiKey":"fixture-key","baseUrl":"https://model.example.test/v1#frag"}`,
		`{"apiKey":"fixture-key","baseUrl":"https:///v1"}`,
		`{"apiKey":"fixture\r\nkey","baseUrl":"https://model.example.test/v1"}`,
	} {
		var account apiAccount
		if json.Unmarshal([]byte(auth), &account) != nil {
			t.Fatal(auth)
		}
		if _, err := account.origin(); err == nil {
			t.Fatalf("untrusted account accepted: %s", auth)
		}
	}
}

func TestAPIAccountSettingsNameOnlyTheDeclaredService(t *testing.T) {
	var account apiAccount
	if json.Unmarshal([]byte(fixtureAccount), &account) != nil {
		t.Fatal("fixture")
	}
	account.BaseURL = "https://model.example.test/v1/"
	direct, err := account.settings(false)
	if err != nil || direct != "model_provider = \"connectops\"\n\n[model_providers.connectops]\nname = \"ConnectOps Provider\"\n"+
		"base_url = \"https://model.example.test/v1\"\nwire_api = \"responses\"\nrequires_openai_auth = false\nenv_key = \"CONNECTOPS_MODEL_API_KEY\"\n" {
		t.Fatalf("direct settings: %q %v", direct, err)
	}
	routed, err := account.settings(true)
	if err != nil || !strings.Contains(routed, "base_url = \"https://127.0.0.1:24680/v1\"\n") || strings.Contains(routed, "model.example.test") {
		t.Fatalf("routed settings: %q %v", routed, err)
	}
	for _, settings := range []string{direct, routed} {
		if strings.Contains(settings, "fixture-key") || strings.Contains(settings, "openai_base_url") {
			t.Fatal("the key or a built-in provider leaked into the API key settings")
		}
	}
	account.BaseURL = "https://model.example.test/openai/v1"
	origin, err := account.origin()
	if err != nil || origin.target.String() != "https://model.example.test" || origin.base != "/openai/v1" || origin.setting != "" {
		t.Fatalf("origin: %+v %v", origin, err)
	}
}

func TestLoginFilesStayOnTheCLIOrigins(t *testing.T) {
	key := loginOrigin(json.RawMessage(`{"OPENAI_API_KEY":"fixture-key","tokens":null}`))
	chat := loginOrigin(json.RawMessage(`{"tokens":{"access_token":"fixture"},"OPENAI_API_KEY":null}`))
	if key.target.String() != "https://api.openai.com" || key.base != "/v1" || key.setting != "openai_base_url" ||
		chat.target.String() != "https://chatgpt.com" || chat.base != "/backend-api" || chat.setting != "chatgpt_base_url" {
		t.Fatalf("login origins changed: %+v %+v", key, chat)
	}
}

func TestOriginForwardsOnlyItsOwnPrefix(t *testing.T) {
	for _, tc := range []struct {
		target, base string
		from, want   string
	}{
		{"https://model.example.test", "/v1", "https://127.0.0.1:24680/v1/responses", "https://model.example.test/v1/responses"},
		{"https://model.example.test", "/openai/v1", "https://127.0.0.1:24680/openai/v1/responses", "https://model.example.test/openai/v1/responses"},
		{"https://api.openai.com", "/v1", "https://127.0.0.1:24680/responses", "https://api.openai.com/v1/responses"},
		{"https://chatgpt.com", "/backend-api", "https://127.0.0.1:24680/backend-api/codex/responses", "https://chatgpt.com/backend-api/codex/responses"},
	} {
		origin := modelOrigin{target: mustURL(tc.target), base: tc.base}
		in := httptest.NewRequest(http.MethodPost, tc.from, nil)
		forwarded := httputil.ProxyRequest{In: in, Out: in.Clone(in.Context())}
		origin.forward(&forwarded)
		// An empty Host field sends the URL's host, so nothing names the loopback listener.
		if forwarded.Out.URL.String() != tc.want || forwarded.Out.Host != "" {
			t.Fatalf("%s %s forwarded to %s host %q", tc.target, tc.from, forwarded.Out.URL, forwarded.Out.Host)
		}
	}
}
