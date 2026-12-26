package cloud

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/url"
	"os"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/jwt"
)

// google asks who the machine is, or reads the key file of a service account outside of Google.
func (i *Identity) google(ctx context.Context, scope string) (string, time.Duration, error) {
	file := i.env("GOOGLE_APPLICATION_CREDENTIALS")
	if file == "" {
		address := "http://" + i.or("GCE_METADATA_HOST", "169.254.169.254") + "/computeMetadata/v1/instance/service-accounts/default/token?"

		return i.oauth(ctx, http.MethodGet, address+url.Values{"scopes": {scope}}.Encode(), map[string]string{"Metadata-Flavor": "Google"}, nil)
	}
	text, err := os.ReadFile(file)
	if err != nil {
		return "", 0, errors.New("the file of GOOGLE_APPLICATION_CREDENTIALS cannot be read")
	}
	var account struct {
		Type   string `json:"type"`
		Email  string `json:"client_email"`
		KeyID  string `json:"private_key_id"`
		Key    string `json:"private_key"`
		Tokens string `json:"token_uri"`
	}
	if err := json.Unmarshal(text, &account); err != nil || account.Type != "service_account" {
		return "", 0, errors.New("GOOGLE_APPLICATION_CREDENTIALS is not the key file of a service account")
	}
	config := &jwt.Config{
		Email: account.Email, PrivateKey: []byte(account.Key), PrivateKeyID: account.KeyID, Scopes: []string{scope},
		TokenURL: cmp.Or(account.Tokens, "https://oauth2.googleapis.com/token"),
	}
	token, err := config.TokenSource(context.WithValue(ctx, oauth2.HTTPClient, i.client)).Token()
	if err != nil {
		return "", 0, errors.New("Google does not vouch for the service account of GOOGLE_APPLICATION_CREDENTIALS")
	}

	return token.AccessToken, token.Expiry.Sub(i.now()), nil
}
