package schemaregistry

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/riferrei/srclient"
)

var (
	_ resource.Resource                   = &schemaResource{}
	_ resource.ResourceWithConfigure      = &schemaResource{}
	_ resource.ResourceWithImportState    = &schemaResource{}
	_ resource.ResourceWithIdentity       = &schemaResource{}
	_ resource.ResourceWithValidateConfig = &schemaResource{}
)

// schemaTypes are the schema types supported by Schema Registry.
var schemaTypes = []string{string(srclient.Avro), string(srclient.Protobuf), string(srclient.Json)}

// compatibilityLevels are the Schema Registry compatibility levels.
var compatibilityLevels = []string{"BACKWARD", "BACKWARD_TRANSITIVE", "FORWARD", "FORWARD_TRANSITIVE", "FULL", "FULL_TRANSITIVE", "NONE"}

// schemaResourceIdentityModel is the resource identity: the subject name.
type schemaResourceIdentityModel struct {
	Subject types.String `tfsdk:"subject"`
}

func newSchemaResource() resource.Resource {
	return &schemaResource{}
}

type schemaResource struct {
	client *srclient.SchemaRegistryClient
}

type schemaReferenceModel struct {
	Name    types.String `tfsdk:"name"`
	Subject types.String `tfsdk:"subject"`
	Version types.Int64  `tfsdk:"version"`
}

type schemaResourceModel struct {
	ID            types.String           `tfsdk:"id"`
	Subject       types.String           `tfsdk:"subject"`
	Schema        schemaString           `tfsdk:"schema"`
	SchemaType    types.String           `tfsdk:"schema_type"`
	SchemaID      types.Int64            `tfsdk:"schema_id"`
	Version       types.Int64            `tfsdk:"version"`
	Compatibility types.String           `tfsdk:"compatibility"`
	Reference     []schemaReferenceModel `tfsdk:"reference"`
}

func (r *schemaResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_schema"
}

func (r *schemaResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a schema (and its versions) in the Schema Registry under a subject.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The subject of the schema.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"subject": schema.StringAttribute{
				MarkdownDescription: "The subject related to the schema.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"schema": schema.StringAttribute{
				MarkdownDescription: "The schema string. For `AVRO` and `JSON` schemas it must be valid JSON and is compared as normalized JSON; `PROTOBUF` schemas are compared ignoring whitespace.",
				Required:            true,
				CustomType:          schemaStringType{},
			},
			"schema_type": schema.StringAttribute{
				MarkdownDescription: "The schema type: `AVRO`, `PROTOBUF` or `JSON`. Defaults to `AVRO`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(string(srclient.Avro)),
				Validators: []validator.String{
					stringvalidator.OneOf(schemaTypes...),
				},
			},
			"schema_id": schema.Int64Attribute{
				MarkdownDescription: "The ID of the schema.",
				Computed:            true,
			},
			"version": schema.Int64Attribute{
				MarkdownDescription: "The schema version.",
				Computed:            true,
			},
			"compatibility": schema.StringAttribute{
				MarkdownDescription: "The compatibility level of the subject: `BACKWARD`, `BACKWARD_TRANSITIVE`, `FORWARD`, `FORWARD_TRANSITIVE`, `FULL`, `FULL_TRANSITIVE` or `NONE`.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					stringvalidator.OneOfCaseInsensitive(compatibilityLevels...),
				},
			},
		},
		Blocks: map[string]schema.Block{
			"reference": schema.ListNestedBlock{
				MarkdownDescription: "The referenced schema list.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							MarkdownDescription: "The referenced schema name.",
							Required:            true,
						},
						"subject": schema.StringAttribute{
							MarkdownDescription: "The referenced schema subject.",
							Required:            true,
						},
						"version": schema.Int64Attribute{
							MarkdownDescription: "The referenced schema version.",
							Required:            true,
						},
					},
				},
			},
		},
	}
}

func (r *schemaResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = identityschema.Schema{
		Attributes: map[string]identityschema.Attribute{
			"subject": identityschema.StringAttribute{
				RequiredForImport: true,
				Description:       "The subject the schema is registered under.",
			},
		},
	}
}

func (r *schemaResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*srclient.SchemaRegistryClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("Expected *srclient.SchemaRegistryClient, got: %T.", req.ProviderData))
		return
	}
	r.client = client
}

func (r *schemaResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan schemaResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	subject := plan.Subject.ValueString()
	if _, err := r.client.CreateSchema(subject, plan.Schema.ValueString(), schemaTypeOf(plan.SchemaType), expandReferences(plan.Reference)...); err != nil {
		resp.Diagnostics.AddError("Failed to create schema", fmt.Sprintf("subject %q: %s", subject, errorDetail(err)))
		return
	}

	if !plan.Compatibility.IsNull() && !plan.Compatibility.IsUnknown() && plan.Compatibility.ValueString() != "" {
		if _, err := r.client.ChangeSubjectCompatibilityLevel(subject, srclient.CompatibilityLevel(plan.Compatibility.ValueString())); err != nil {
			resp.Diagnostics.AddError("Failed to set compatibility level", fmt.Sprintf("subject %q: %s", subject, errorDetail(err)))
			return
		}
	}

	plan.ID = types.StringValue(subject)
	if found := r.readInto(ctx, &plan, &resp.Diagnostics); resp.Diagnostics.HasError() {
		return
	} else if !found {
		resp.Diagnostics.AddError("Failed to read schema after create", fmt.Sprintf("subject %q not found immediately after creation", subject))
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	resp.Diagnostics.Append(resp.Identity.Set(ctx, schemaResourceIdentityModel{Subject: plan.ID})...)
}

func (r *schemaResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state schemaResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	found := r.readInto(ctx, &state, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	resp.Diagnostics.Append(resp.Identity.Set(ctx, schemaResourceIdentityModel{Subject: state.ID})...)
}

func (r *schemaResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state schemaResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	subject := plan.ID.ValueString()
	if _, err := r.client.CreateSchema(subject, plan.Schema.ValueString(), schemaTypeOf(plan.SchemaType), expandReferences(plan.Reference)...); err != nil {
		if code := registryErrorCode(err); code == errCodeIncompatible || code == errCodeInvalidSchema {
			resp.Diagnostics.AddError("Invalid schema", fmt.Sprintf("invalid \"schema\": incompatible\n\nsubject %q: %s", subject, errorDetail(err)))
			return
		}
		resp.Diagnostics.AddError("Failed to update schema", fmt.Sprintf("subject %q: %s", subject, errorDetail(err)))
		return
	}

	if !plan.Compatibility.Equal(state.Compatibility) && !plan.Compatibility.IsNull() && !plan.Compatibility.IsUnknown() && plan.Compatibility.ValueString() != "" {
		if _, err := r.client.ChangeSubjectCompatibilityLevel(subject, srclient.CompatibilityLevel(plan.Compatibility.ValueString())); err != nil {
			resp.Diagnostics.AddError("Failed to set compatibility level", fmt.Sprintf("subject %q: %s", subject, errorDetail(err)))
			return
		}
	}

	if found := r.readInto(ctx, &plan, &resp.Diagnostics); resp.Diagnostics.HasError() {
		return
	} else if !found {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	resp.Diagnostics.Append(resp.Identity.Set(ctx, schemaResourceIdentityModel{Subject: plan.ID})...)
}

func (r *schemaResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state schemaResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	subject := state.ID.ValueString()
	// Since srclient 0.7.4 a subject must be soft-deleted then hard-deleted.
	// A subject that is already soft-deleted (for example by an earlier
	// Delete whose permanent delete failed) goes on to the permanent delete;
	// one that is already gone is done.
	tflog.Debug(ctx, "Deleting subject", map[string]any{"subject": subject})
	if err := r.client.DeleteSubject(subject, false); err != nil {
		switch {
		case registryErrorCode(err) == errCodeSubjectSoftDeleted:
		case isNotFound(err):
			return
		default:
			resp.Diagnostics.AddError("Failed to delete schema", fmt.Sprintf("subject %q: soft delete: %s", subject, errorDetail(err)))
			return
		}
	}
	if err := r.client.DeleteSubject(subject, true); err != nil && !isNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete schema", fmt.Sprintf("subject %q: permanent delete: %s", subject, errorDetail(err)))
		return
	}
}

func (r *schemaResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughWithIdentity(ctx, path.Root("id"), path.Root("subject"), req, resp)
}

// readInto fetches the latest schema for m.ID's subject and populates m.
// Returns false (without diagnostics) when the subject no longer exists.
func (r *schemaResource) readInto(ctx context.Context, m *schemaResourceModel, diags *diag.Diagnostics) (found bool) {
	subject := m.ID.ValueString()

	sch, err := r.client.GetLatestSchema(subject)
	if err != nil {
		if isNotFound(err) {
			tflog.Warn(ctx, "Subject not found in Schema Registry", map[string]any{"subject": subject, "error": err.Error()})
			return false
		}
		diags.AddError("Failed to read schema", fmt.Sprintf("subject %q: %s", subject, errorDetail(err)))
		return false
	}

	compatibility, err := r.client.GetCompatibilityLevel(subject, true)
	if err != nil {
		diags.AddError("Failed to read compatibility level", fmt.Sprintf("subject %q: %s", subject, errorDetail(err)))
		return false
	}

	schemaType := srclient.Avro
	if t := sch.SchemaType(); t != nil && *t != "" {
		schemaType = *t
	}

	// Keep the configured text when the registry stores a canonicalized form
	// of the same schema (Schema Registry re-renders PROTOBUF schemas): if the
	// prior value resolves to the latest registered schema, it is the same
	// schema. AVRO and JSON keep storing the registry's text as before.
	registered := sch.Schema()
	if schemaType == srclient.Protobuf && !m.Schema.IsNull() && !m.Schema.IsUnknown() && m.Schema.ValueString() != registered {
		match, err := r.client.LookupSchema(subject, m.Schema.ValueString(), schemaType, sch.References()...)
		switch {
		case err != nil:
			tflog.Debug(ctx, "PROTOBUF schema lookup failed; using the registry's text", map[string]any{"subject": subject, "error": err.Error()})
		case match.ID() == sch.ID():
			registered = m.Schema.ValueString()
		}
	}

	m.Subject = types.StringValue(subject)
	m.Schema = newSchemaString(registered)
	m.SchemaType = types.StringValue(string(schemaType))
	m.SchemaID = types.Int64Value(int64(sch.ID()))
	m.Version = types.Int64Value(int64(sch.Version()))
	m.Reference = flattenReferences(sch.References())
	if compatibility != nil {
		m.Compatibility = types.StringValue(string(*compatibility))
	}
	return true
}

// ValidateConfig requires AVRO and JSON schemas to be valid JSON, as the
// previous jsontypes.Normalized schema type did for every schema.
func (r *schemaResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config schemaResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if config.Schema.IsNull() || config.Schema.IsUnknown() || config.SchemaType.IsUnknown() {
		return
	}
	if schemaTypeOf(config.SchemaType) == srclient.Protobuf {
		return
	}
	if !json.Valid([]byte(config.Schema.ValueString())) {
		resp.Diagnostics.AddAttributeError(path.Root("schema"), "Invalid JSON String Value",
			"AVRO and JSON schemas must be valid JSON. Set schema_type = \"PROTOBUF\" for Protobuf schemas.")
	}
}

// schemaTypeOf maps the schema_type attribute to the client type; null (the
// attribute did not exist before) means AVRO.
func schemaTypeOf(v types.String) srclient.SchemaType {
	if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
		return srclient.Avro
	}
	return srclient.SchemaType(v.ValueString())
}

func expandReferences(references []schemaReferenceModel) []srclient.Reference {
	refs := make([]srclient.Reference, 0, len(references))
	for _, ref := range references {
		refs = append(refs, srclient.Reference{
			Name:    ref.Name.ValueString(),
			Subject: ref.Subject.ValueString(),
			Version: int(ref.Version.ValueInt64()),
		})
	}
	return refs
}

func flattenReferences(references []srclient.Reference) []schemaReferenceModel {
	if len(references) == 0 {
		return nil
	}
	refs := make([]schemaReferenceModel, 0, len(references))
	for _, ref := range references {
		refs = append(refs, schemaReferenceModel{
			Name:    types.StringValue(ref.Name),
			Subject: types.StringValue(ref.Subject),
			Version: types.Int64Value(int64(ref.Version)),
		})
	}
	return refs
}
