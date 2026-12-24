// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package nsxt

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/vmware/vsphere-automation-sdk-go/services/nsxt/model"
)

const defaultOrgID = "default"

func dataSourceNsxtPolicyProject() *schema.Resource {
	return &schema.Resource{
		Read: dataSourceNsxtPolicyProjectRead,

		Schema: map[string]*schema.Schema{
			"id":           getDataSourceIDSchema(),
			"display_name": getDataSourceDisplayNameSchema(),
			"description":  getDataSourceDescriptionSchema(),
			"path":         getPathSchema(),
			"short_id": {
				Type:         schema.TypeString,
				Optional:     true,
				ValidateFunc: validateID(),
			},
			"site_info": getSiteInfoSchema(),
			"tier0_gateway_paths": {
				Type: schema.TypeList,
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
				Computed: true,
			},
			"external_ipv4_blocks": {
				Type: schema.TypeList,
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
				Computed: true,
			},
			"ipv6_blocks": {
				Type: schema.TypeList,
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
				Computed: true,
			},
		},
	}
}

func getSiteInfoSchema() *schema.Schema {
	return &schema.Schema{
		Type: schema.TypeList,
		Elem: &schema.Resource{
			Schema: map[string]*schema.Schema{
				"edge_cluster_paths": {
					Type: schema.TypeList,
					Elem: &schema.Schema{
						Type:         schema.TypeString,
						ValidateFunc: validatePolicyPath(),
					},
					Optional: true,
				},
				"site_path": {
					Type:         schema.TypeString,
					Optional:     true,
					ValidateFunc: validatePolicyPath(),
				},
			},
		},
		Optional: true,
	}
}
func dataSourceNsxtPolicyProjectRead(d *schema.ResourceData, m interface{}) error {
	connector := getPolicyConnector(m)
	sessionContext := projectSessionContext(d, m)
	client := cliProjectsClient(sessionContext, connector)
	if client == nil {
		return policyResourceNotSupportedError()
	}

	obj, err := lookupPolicyObject(d, "Project",
		func(id string) (model.Project, error) { return client.Get(defaultOrgID, id, nil) },
		func(cursor *string) ([]model.Project, *string, error) {
			page, err := client.List(defaultOrgID, cursor, nil, nil, nil, nil, nil, nil)
			return page.Results, page.Cursor, err
		}, func(item model.Project) *string { return item.DisplayName })
	if err != nil {
		return err
	}
	if err = setLookupResult(d, obj.Id, obj.DisplayName, obj.Description, obj.Path); err != nil {
		return err
	}

	var siteInfosList []map[string]interface{}
	for _, item := range obj.SiteInfos {
		data := make(map[string]interface{})
		data["edge_cluster_paths"] = item.EdgeClusterPaths
		data["site_path"] = item.SitePath
		siteInfosList = append(siteInfosList, data)
	}
	d.Set("site_info", siteInfosList)
	d.Set("tier0_gateway_paths", obj.Tier0s)
	d.Set("external_ipv4_blocks", obj.ExternalIpv4Blocks)
	if obj.Ipv6Blocks != nil {
		d.Set("ipv6_blocks", obj.Ipv6Blocks)
	}

	return nil
}
