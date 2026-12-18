// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package nsxt

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/vmware/vsphere-automation-sdk-go/services/nsxt/model"
)

func dataSourceNsxtPolicyDistributedVxlanConnection() *schema.Resource {
	return &schema.Resource{
		Read: dataSourceNsxtPolicyDistributedVxlanConnectionRead,

		Schema: map[string]*schema.Schema{
			"discovered_site_id": discoveredSiteSchema(),
			"id":                 getDataSourceIDSchema(),
			"path":               getPathSchema(),
			"display_name":       getOptionalDisplayNameSchema(true),
			"description":        getDescriptionSchema(),
		},
	}
}

func dataSourceNsxtPolicyDistributedVxlanConnectionRead(d *schema.ResourceData, m interface{}) error {
	if site := d.Get("discovered_site_id").(string); site != "" || isPolicyGlobalManager(m) {
		ctx, connector, err := connectionLookupClient(m, site)
		if err != nil {
			return err
		}
		objects := cliDistributedVxlanConnectionsClient(ctx, connector)
		if objects == nil {
			return policyResourceNotSupportedError()
		}
		obj, err := lookupPolicyObject(d, "DistributedVxlanConnection", objects.Get,
			func(cursor *string) ([]model.DistributedVxlanConnection, *string, error) {
				page, err := objects.List(cursor, nil, nil, nil, nil, nil)
				return page.Results, page.Cursor, err
			}, func(item model.DistributedVxlanConnection) *string { return item.DisplayName })
		if err != nil {
			return err
		}
		return setLookupResult(d, obj.Id, obj.DisplayName, obj.Description, obj.Path)
	}
	connector := getPolicyConnector(m)

	_, err := policyDataSourceResourceReadWithValidation(d, connector, getSessionContext(d, m), "DistributedVxlanConnection", nil, false)
	if err != nil {
		return err
	}

	return nil
}
