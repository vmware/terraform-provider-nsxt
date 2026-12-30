// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package nsxt

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/vmware/vsphere-automation-sdk-go/services/nsxt/model"
)

func dataSourceNsxtVpcSubnet() *schema.Resource {
	return &schema.Resource{
		Read: dataSourceNsxtVpcSubnetRead,

		Schema: map[string]*schema.Schema{
			"id":           getDataSourceIDSchema(),
			"display_name": getDataSourceExtendedDisplayNameSchema(),
			"description":  getDataSourceDescriptionSchema(),
			"path":         getPathSchema(),
			"context":      getContextSchemaExtended(true, false, true, true),
		},
	}
}

func dataSourceNsxtVpcSubnetRead(d *schema.ResourceData, m interface{}) error {
	connector := getPolicyConnector(m)
	ctx := getSessionContext(d, m)
	if isPolicyGlobalManager(m) {
		client := cliVpcSubnetsClient(ctx, connector)
		if client == nil {
			return policyResourceNotSupportedError()
		}
		parents := getVpcParentsFromContext(ctx)
		subnet, err := lookupPolicyObject(d, "VpcSubnet",
			func(id string) (model.VpcSubnet, error) {
				return client.Get(parents[0], parents[1], parents[2], id)
			},
			func(cursor *string) ([]model.VpcSubnet, *string, error) {
				page, err := client.List(parents[0], parents[1], parents[2], cursor, nil, nil, nil, nil, nil)
				return page.Results, page.Cursor, err
			},
			func(item model.VpcSubnet) *string { return item.DisplayName })
		if err != nil {
			return err
		}
		return setLookupResult(d, subnet.Id, subnet.DisplayName, subnet.Description, subnet.Path)
	}

	objID := d.Get("id").(string)

	if _, ok := cacheAwareDataSourceReadByID[model.VpcSubnet](d, m, connector, objID, resourceTypeVpcSubnet, model.VpcSubnetBindingType()); ok {
		return nil
	}

	_, err := policyDataSourceResourceReadWithValidation(d, connector, ctx, "VpcSubnet", nil, false)
	if err != nil {
		return err
	}

	return nil
}
