package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ datasource.DataSource = &bundleIDDataSource{}

func newBundleIDDataSource() datasource.DataSource { return &bundleIDDataSource{} }

type bundleIDDataSource struct {
	client *apiClient
}

type bundleIDDataSourceModel struct {
	Id         types.String `tfsdk:"id"`
	Identifier types.String `tfsdk:"identifier"`
	Name       types.String `tfsdk:"name"`
	Platform   types.String `tfsdk:"platform"`
	SeedId     types.String `tfsdk:"seed_id"`
}

func (d *bundleIDDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_bundle_id"
}

func (d *bundleIDDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: `Looks up a bundle ID (an App ID) in the Apple Developer account by its exact identifier.

The lookup fails unless exactly one bundle ID visible to the API key has that identifier.`,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The App Store Connect ID of the bundle ID.",
			},
			"identifier": schema.StringAttribute{
				Required:            true,
				Validators:          []validator.String{bundleIdentifierValidator{}},
				MarkdownDescription: "The bundle identifier, e.g. `com.example.app`.",
			},
			"name": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The name of the bundle ID.",
			},
			"platform": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The platform of the bundle ID: `IOS`, `MAC_OS` or `UNIVERSAL`.",
			},
			"seed_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The seed ID (App ID prefix) of the bundle ID.",
			},
		},
	}
}

func (d *bundleIDDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*apiClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Data Source Configure Type", fmt.Sprintf("Expected *apiClient, got: %T", req.ProviderData))
		return
	}
	d.client = client
}

func (d *bundleIDDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config bundleIDDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	identifier, err := parseBundleIdentifier(config.Identifier.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("identifier"), "Invalid Configuration", err.Error())
		return
	}

	matches, err := d.client.findBundleIDsByIdentifier(ctx, string(identifier))
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to look up bundle ID: %s", err))
		return
	}
	if len(matches) == 0 {
		resp.Diagnostics.AddAttributeError(path.Root("identifier"), "Bundle ID Not Found", fmt.Sprintf("No bundle ID with identifier %q is visible to this API key.", identifier))
		return
	}
	if len(matches) > 1 {
		resp.Diagnostics.AddAttributeError(path.Root("identifier"), "Multiple Bundle IDs Found", fmt.Sprintf("%d bundle IDs with identifier %q are visible to this API key.", len(matches), identifier))
		return
	}

	found := matches[0]
	config.Id = types.StringValue(found.ID)
	config.Name = stringOrNull(found.Attributes.Name)
	config.Platform = stringOrNull(found.Attributes.Platform)
	config.SeedId = stringOrNull(found.Attributes.SeedID)
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
