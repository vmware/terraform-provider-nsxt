// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package nsxt

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/vmware/vsphere-automation-sdk-go/runtime/bindings"
	"github.com/vmware/vsphere-automation-sdk-go/services/nsxt/model"
)

func dataSourceNsxtVPC() *schema.Resource {
	return &schema.Resource{
		Read: dataSourceNsxtVPCRead,
		Schema: map[string]*schema.Schema{
			"id":           getDataSourceIDSchema(),
			"display_name": getDataSourceDisplayNameSchema(),
			"description":  getDataSourceDescriptionSchema(),
			"path":         getPathSchema(),
			"context":      getContextSchemaExtended(true, false, false, true),
			"short_id": {
				Type:         schema.TypeString,
				Optional:     true,
				ValidateFunc: validateID(),
			},
		},
	}
}

func dataSourceNsxtVPCRead(d *schema.ResourceData, m interface{}) error {
	connector := getPolicyConnector(m)
	if isPolicyGlobalManager(m) {
		ctx := getSessionContext(d, m)
		if ctx.ProjectID == "" {
			return fmt.Errorf("Global Manager VPC lookup requires a project ID")
		}
		vpcs := cliVpcsClient(ctx, connector)
		obj, err := lookupPolicyObject(d, "Vpc",
			func(id string) (model.Vpc, error) { return vpcs.Get(defaultOrgID, ctx.ProjectID, id) },
			func(cursor *string) ([]model.Vpc, *string, error) {
				page, err := vpcs.List(defaultOrgID, ctx.ProjectID, cursor, nil, nil, nil, nil, nil)
				return page.Results, page.Cursor, err
			}, func(item model.Vpc) *string { return item.DisplayName })
		if err != nil {
			return err
		}
		d.Set("short_id", obj.ShortId)
		return setLookupResult(d, obj.Id, obj.DisplayName, obj.Description, obj.Path)
	}
	objID := d.Get("id").(string)
	if obj, ok := cacheAwareDataSourceReadByID[model.Vpc](d, m, connector, objID, resourceTypeVpc, model.VpcBindingType()); ok {
		d.Set("short_id", obj.ShortId)
		return nil
	}

	obj, err := policyDataSourceResourceRead(d, connector, getSessionContext(d, m), "Vpc", nil)
	if err != nil {
		return err
	}

	converter := bindings.NewTypeConverter()
	dataValue, errors := converter.ConvertToGolang(obj, model.VpcBindingType())
	if len(errors) > 0 {
		return errors[0]
	}
	vpc := dataValue.(model.Vpc)

	d.Set("short_id", vpc.ShortId)

	return nil
}
