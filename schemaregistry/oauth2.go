package schemaregistry

import (
	"context"
	"net/http"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
)

type OAuth2Config struct {
	TokenURL     string
	ClientID     string
	ClientSecret string
	Scopes       []string
}

type OAuth2Client struct {
	config     *OAuth2Config
	httpClient *http.Client
}

// oauth2HTTPTimeout bounds token requests so an unresponsive token endpoint
// cannot hang a plan or apply.
const oauth2HTTPTimeout = 30 * time.Second

func NewOAuth2Client(config *OAuth2Config) *OAuth2Client {
	return &OAuth2Client{
		config:     config,
		httpClient: &http.Client{Timeout: oauth2HTTPTimeout},
	}
}

func (c *OAuth2Client) getToken(ctx context.Context) (*oauth2.Token, error) {
	config := &clientcredentials.Config{
		ClientID:     c.config.ClientID,
		ClientSecret: c.config.ClientSecret,
		TokenURL:     c.config.TokenURL,
		Scopes:       c.config.Scopes,
	}

	// The oauth2 package takes its HTTP client from the context; without it
	// the default client (no timeout) is used.
	return config.Token(context.WithValue(ctx, oauth2.HTTPClient, c.httpClient))
}
