package schemaregistry

import (
	"context"
	"fmt"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/riferrei/srclient"
)

var (
	_ provider.Provider                   = &schemaRegistryProvider{}
	_ provider.ProviderWithListResources  = &schemaRegistryProvider{}
	_ provider.ProviderWithValidateConfig = &schemaRegistryProvider{}
)

type schemaRegistryProvider struct {
	version string
}

// New returns a constructor for the framework provider.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &schemaRegistryProvider{version: version}
	}
}

func (p *schemaRegistryProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "schemaregistry"
	resp.Version = p.version
}

func (p *schemaRegistryProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"schema_registry_url": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "The Schema Registry URL. May also be set via the `SCHEMA_REGISTRY_URL` environment variable.",
			},
			"username": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Username for basic authentication. May also be set via `SCHEMA_REGISTRY_USERNAME`.",
			},
			"password": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "Password for basic authentication. May also be set via `SCHEMA_REGISTRY_PASSWORD`.",
			},
			"bearer_token": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "Static bearer token for authentication. May also be set via `SCHEMA_REGISTRY_BEARER_TOKEN`.",
			},
			"oauth2_token_url": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "OAuth2 token endpoint URL. May also be set via `SCHEMA_REGISTRY_OAUTH2_TOKEN_URL`.",
			},
			"oauth2_client_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "OAuth2 client ID. May also be set via `SCHEMA_REGISTRY_OAUTH2_CLIENT_ID`.",
			},
			"oauth2_client_secret": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "OAuth2 client secret. May also be set via `SCHEMA_REGISTRY_OAUTH2_CLIENT_SECRET`.",
			},
			"oauth2_scopes": schema.ListAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "OAuth2 scopes to request.",
			},
		},
	}
}

type schemaRegistryProviderModel struct {
	URL                types.String `tfsdk:"schema_registry_url"`
	Username           types.String `tfsdk:"username"`
	Password           types.String `tfsdk:"password"`
	BearerToken        types.String `tfsdk:"bearer_token"`
	OAuth2TokenURL     types.String `tfsdk:"oauth2_token_url"`
	OAuth2ClientID     types.String `tfsdk:"oauth2_client_id"`
	OAuth2ClientSecret types.String `tfsdk:"oauth2_client_secret"`
	OAuth2Scopes       types.List   `tfsdk:"oauth2_scopes"`
}

func (p *schemaRegistryProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config schemaRegistryProviderModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	url := stringOrEnv(config.URL, "SCHEMA_REGISTRY_URL")
	username := stringOrEnv(config.Username, "SCHEMA_REGISTRY_USERNAME")
	password := stringOrEnv(config.Password, "SCHEMA_REGISTRY_PASSWORD")
	bearerToken := stringOrEnv(config.BearerToken, "SCHEMA_REGISTRY_BEARER_TOKEN")
	oauth2TokenURL := stringOrEnv(config.OAuth2TokenURL, "SCHEMA_REGISTRY_OAUTH2_TOKEN_URL")
	oauth2ClientID := stringOrEnv(config.OAuth2ClientID, "SCHEMA_REGISTRY_OAUTH2_CLIENT_ID")
	oauth2ClientSecret := stringOrEnv(config.OAuth2ClientSecret, "SCHEMA_REGISTRY_OAUTH2_CLIENT_SECRET")

	if url == "" {
		resp.Diagnostics.AddAttributeError(
			path.Root("schema_registry_url"),
			"Missing Schema Registry URL",
			"schema_registry_url must be set in the configuration or via the SCHEMA_REGISTRY_URL environment variable.",
		)
		return
	}

	hasBasicAuth := username != "" && password != ""
	hasOAuth2 := oauth2TokenURL != "" && oauth2ClientID != "" && oauth2ClientSecret != ""

	authMethods := 0
	if hasBasicAuth {
		authMethods++
	}
	if bearerToken != "" {
		authMethods++
	}
	if hasOAuth2 {
		authMethods++
	}
	if authMethods > 1 {
		resp.Diagnostics.AddError(
			"Conflicting authentication methods",
			"only one of username/password, bearer_token, or oauth2 can be set",
		)
		return
	}

	if !hasBasicAuth && (username != "" || password != "") {
		resp.Diagnostics.AddWarning(
			"Incomplete basic authentication settings",
			"Only one of username and password is set, so basic authentication is not used. Set both, in the configuration or via SCHEMA_REGISTRY_USERNAME and SCHEMA_REGISTRY_PASSWORD.",
		)
	}
	if !hasOAuth2 && (oauth2TokenURL != "" || oauth2ClientID != "" || oauth2ClientSecret != "") {
		resp.Diagnostics.AddWarning(
			"Incomplete OAuth2 settings",
			"OAuth2 needs oauth2_token_url, oauth2_client_id and oauth2_client_secret; not all are set, so OAuth2 is not used.",
		)
	}

	ctx = tflog.SetField(ctx, "schema_registry_url", redactURL(url))
	client := srclient.CreateSchemaRegistryClient(url)
	switch {
	case hasBasicAuth:
		tflog.Debug(ctx, "Configuring Schema Registry client", map[string]any{"auth": "basic"})
		client.SetCredentials(username, password)
	case bearerToken != "":
		tflog.Debug(ctx, "Configuring Schema Registry client", map[string]any{"auth": "bearer_token"})
		client.SetBearerToken(bearerToken)
	case hasOAuth2:
		tflog.Debug(ctx, "Configuring Schema Registry client", map[string]any{"auth": "oauth2", "oauth2_token_url": redactURL(oauth2TokenURL)})
		var scopes []string
		if !config.OAuth2Scopes.IsNull() && !config.OAuth2Scopes.IsUnknown() {
			resp.Diagnostics.Append(config.OAuth2Scopes.ElementsAs(ctx, &scopes, false)...)
			if resp.Diagnostics.HasError() {
				return
			}
		}
		token, err := getToken(ctx, oauth2TokenURL, oauth2ClientID, oauth2ClientSecret, scopes)
		if err != nil {
			resp.Diagnostics.AddError("Failed to obtain OAuth2 token", fmt.Sprintf("token URL %s: %s", redactURL(oauth2TokenURL), err))
			return
		}
		client.SetBearerToken(token)
	default:
		tflog.Debug(ctx, "Configuring Schema Registry client", map[string]any{"auth": "none"})
	}

	resp.ResourceData = client
	resp.DataSourceData = client
	resp.ListResourceData = client
}

func (p *schemaRegistryProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		newSchemaResource,
	}
}

func (p *schemaRegistryProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		newSchemaDataSource,
	}
}

// ValidateConfig reports conflicting authentication methods set in the
// configuration itself. It applies the same rule Configure already enforces
// (which also counts environment variables), only earlier: a method counts
// when all of its settings are set.
func (p *schemaRegistryProvider) ValidateConfig(ctx context.Context, req provider.ValidateConfigRequest, resp *provider.ValidateConfigResponse) {
	var config schemaRegistryProviderModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	set := func(v types.String) bool { return !v.IsNull() && !v.IsUnknown() && v.ValueString() != "" }

	methods := 0
	if set(config.Username) && set(config.Password) {
		methods++
	}
	if set(config.BearerToken) {
		methods++
	}
	if set(config.OAuth2TokenURL) && set(config.OAuth2ClientID) && set(config.OAuth2ClientSecret) {
		methods++
	}
	if methods > 1 {
		resp.Diagnostics.AddError(
			"Conflicting authentication methods",
			"only one of username/password, bearer_token, or oauth2 can be set",
		)
	}
}

// stringOrEnv returns the configured value when known and non-null, otherwise
// the named environment variable.
func stringOrEnv(v types.String, envKey string) string {
	if !v.IsNull() && !v.IsUnknown() {
		return v.ValueString()
	}
	return os.Getenv(envKey)
}

func getToken(ctx context.Context, tokenURL, clientID, clientSecret string, scopes []string) (string, error) {
	oauth2Client := NewOAuth2Client(&OAuth2Config{
		TokenURL:     tokenURL,
		ClientID:     clientID,
		ClientSecret: clientSecret,
		Scopes:       scopes,
	})
	token, err := oauth2Client.getToken(ctx)
	if err != nil {
		return "", err
	}
	return token.AccessToken, nil
}

func (p *schemaRegistryProvider) ListResources(_ context.Context) []func() list.ListResource {
	return []func() list.ListResource{
		newSchemaListResource,
	}
}
