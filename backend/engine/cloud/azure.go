package cloud

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// azure asks for the managed identity of the machine, of the app or of the pod. AZURE_CLIENT_ID
// says which, when there is more than one.
func (i *Identity) azure(ctx context.Context, resource string) (string, time.Duration, error) {
	client := i.env("AZURE_CLIENT_ID")
	if file := i.env("AZURE_FEDERATED_TOKEN_FILE"); file != "" {
		assertion, err := os.ReadFile(file)
		if err != nil {
			return "", 0, errors.New("the file of AZURE_FEDERATED_TOKEN_FILE cannot be read")
		}
		address := strings.TrimSuffix(i.or("AZURE_AUTHORITY_HOST", "https://login.microsoftonline.com"), "/")

		return i.oauth(ctx, http.MethodPost, address+"/"+url.PathEscape(i.env("AZURE_TENANT_ID"))+"/oauth2/v2.0/token", nil, url.Values{
			"grant_type": {"client_credentials"}, "client_id": {client}, "scope": {resource + "/.default"},
			"client_assertion_type": {"urn:ietf:params:oauth:client-assertion-type:jwt-bearer"},
			"client_assertion":      {strings.TrimSpace(string(assertion))},
		})
	}

	query := url.Values{"resource": {resource}}
	if client != "" {
		query.Set("client_id", client)
	}
	if address := i.env("IDENTITY_ENDPOINT"); address != "" {
		query.Set("api-version", "2019-08-01")

		return i.app(ctx, address+"?"+query.Encode())
	}
	query.Set("api-version", "2018-02-01")
	address := strings.TrimSuffix(i.or("AZURE_POD_IDENTITY_AUTHORITY_HOST", "http://169.254.169.254"), "/")

	return i.oauth(ctx, http.MethodGet, address+"/metadata/identity/oauth2/token?"+query.Encode(), map[string]string{"Metadata": "true"}, nil)
}

// app is for App Service and Container Apps, which say when the token ends and not how long it lasts.
func (i *Identity) app(ctx context.Context, address string) (string, time.Duration, error) {
	answer, err := i.ask(ctx, http.MethodGet, address, map[string]string{"X-IDENTITY-HEADER": i.env("IDENTITY_HEADER")}, nil)
	if err != nil {
		return "", 0, err
	}
	var found struct {
		Token string  `json:"access_token"`
		Until seconds `json:"expires_on"`
	}
	if err := unmarshal(answer, &found); err != nil {
		return "", 0, err
	}

	return found.Token, time.Unix(int64(found.Until), 0).Sub(i.now()), nil
}
