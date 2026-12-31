// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package nsxt

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/vmware/vsphere-automation-sdk-go/services/nsxt/model"
)

func dataSourceNsxtPolicyRouteController() *schema.Resource {
	return &schema.Resource{
		Read: dataSourceNsxtPolicyRouteControllerRead,

		Schema: map[string]*schema.Schema{
			"discovered_site_id": discoveredSiteSchema(),
			"id":                 getDataSourceIDSchema(),
			"path":               getPathSchema(),
			"display_name":       getOptionalDisplayNameSchema(true),
			"description":        getDescriptionSchema(),
		},
	}
}

func dataSourceNsxtPolicyRouteControllerRead(d *schema.ResourceData, m interface{}) error {
	if site := d.Get("discovered_site_id").(string); site != "" {
		ctx, connector, err := connectionLookupClient(m, site)
		if err != nil {
			return err
		}
		objects := cliRouteControllersClient(ctx, connector)
		if objects == nil {
			return policyResourceNotSupportedError()
		}
		obj, err := lookupPolicyObject(d, "RouteController", objects.Get,
			func(cursor *string) ([]model.RouteController, *string, error) {
				page, err := objects.List(cursor, nil, nil, nil, nil, nil)
				return page.Results, page.Cursor, err
			}, func(item model.RouteController) *string { return item.DisplayName })
		if err != nil {
			return err
		}
		return setLookupResult(d, obj.Id, obj.DisplayName, obj.Description, obj.Path)
	}
	connector := getPolicyConnector(m)

	_, err := policyDataSourceResourceReadWithValidation(d, connector, getSessionContext(d, m), "RouteController", nil, false)
	if err != nil {
		return err
	}

	return nil
}
