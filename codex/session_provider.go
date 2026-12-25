package codex

import (
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
)

// An API key Provider reaches connectops-codex as {"apiKey": "...", "baseUrl": "https://..."}.
// A login file keeps the CLI's own OpenAI provider. An API key gets a dedicated
// provider entry, so that key is only ever sent to the declared model service.
type apiAccount struct {
	APIKey  string `json:"apiKey"`
	BaseURL string `json:"baseUrl"`
}

const (
	apiProvider    = "connectops"
	apiKeyVariable = "CONNECTOPS_MODEL_API_KEY"
	proxyListen    = "https://127.0.0.1:24680"

	errLoginFile  = "Codex Provider auth secret is missing or malformed"
	errFileShape  = "Codex Provider auth secret has an unsupported file shape"
	errAPIAccount = "Codex Provider API key or model endpoint is invalid"
)

// modelOrigin is the one place a session's model requests may go.
type modelOrigin struct {
	target  *url.URL // scheme and host
	base    string   // request path prefix on the target
	setting string   // config key selecting the CLI's built-in provider; empty for an API key
}

// apiAccountOf reports the account behind an authorization value. Every login
// file shape leaves the key empty, so the two kinds never alias.
func apiAccountOf(auth json.RawMessage) (apiAccount, bool) {
	var account apiAccount
	if len(auth) > 256<<10 || json.Unmarshal(auth, &account) != nil || strings.TrimSpace(account.APIKey) == "" {
		return apiAccount{}, false
	}
	return account, true
}

// loginOrigin keeps login files on the CLI's own service: an API key file on the
// OpenAI API, a ChatGPT session on its backend.
func loginOrigin(auth json.RawMessage) modelOrigin {
	var mode authFileShape
	_ = json.Unmarshal(auth, &mode)
	if mode.Tokens != nil {
		return modelOrigin{target: &url.URL{Scheme: "https", Host: "chatgpt.com"}, base: "/backend-api", setting: "chatgpt_base_url"}
	}
	return modelOrigin{target: &url.URL{Scheme: "https", Host: "api.openai.com"}, base: "/v1", setting: "openai_base_url"}
}

func (a apiAccount) origin() (modelOrigin, error) {
	u, err := url.Parse(a.BaseURL)
	if err != nil || strings.ContainsAny(a.APIKey, "\r\n\x00") || len(a.APIKey) > 4096 ||
		u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return modelOrigin{}, errors.New(errAPIAccount)
	}
	return modelOrigin{target: &url.URL{Scheme: u.Scheme, Host: u.Host}, base: strings.TrimRight(u.Path, "/")}, nil
}

// settings writes the provider entry. Behind a forward proxy the entry names the
// loopback proxy, which keeps the session on this one model service.
func (a apiAccount) settings(routed bool) (string, error) {
	base := strings.TrimRight(a.BaseURL, "/")
	if routed {
		origin, err := a.origin()
		if err != nil {
			return "", err
		}
		base = proxyListen + origin.base
	}
	return "model_provider = " + strconv.Quote(apiProvider) + "\n\n[model_providers." + apiProvider + "]\n" +
		"name = \"ConnectOps Provider\"\nbase_url = " + strconv.Quote(base) + "\nwire_api = \"responses\"\n" +
		"requires_openai_auth = false\nenv_key = " + strconv.Quote(apiKeyVariable) + "\n", nil
}
