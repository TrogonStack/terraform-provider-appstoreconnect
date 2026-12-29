package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ datasource.DataSource = &territoriesDataSource{}

func newTerritoriesDataSource() datasource.DataSource { return &territoriesDataSource{} }

type territoriesDataSource struct {
	client *apiClient
}

type territoriesDataSourceModel struct {
	Ids types.Set `tfsdk:"ids"`
}

func (d *territoriesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_territories"
}

func (d *territoriesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists every territory App Store Connect sells apps and in-app purchases in, for an availability that covers all of them.",
		Attributes: map[string]schema.Attribute{
			"ids": schema.SetAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "The IDs of the territories, such as `USA`, `CAN` or `GBR`.",
			},
		},
	}
}

func (d *territoriesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *territoriesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	ids, err := d.client.listTerritoryIDs(ctx)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to list the territories: %s", err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &territoriesDataSourceModel{Ids: territorySet(ids)})...)
}
