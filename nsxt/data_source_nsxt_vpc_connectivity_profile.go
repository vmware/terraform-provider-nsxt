// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package nsxt

import (
	"strconv"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/vmware/vsphere-automation-sdk-go/runtime/bindings"
	"github.com/vmware/vsphere-automation-sdk-go/services/nsxt/model"
)

func dataSourceNsxtVpcConnectivityProfile() *schema.Resource {
	return &schema.Resource{
		Read: dataSourceNsxtVpcConnectivityProfileRead,

		Schema: map[string]*schema.Schema{
			"id":           getDataSourceIDSchema(),
			"display_name": getDataSourceDisplayNameSchema(),
			"description":  getDataSourceDescriptionSchema(),
			"path":         getPathSchema(),
			"context":      getContextSchemaExtended(true, false, false, true),
			"is_default": {
				Type:         schema.TypeBool,
				Optional:     true,
				ExactlyOneOf: []string{"id", "display_name", "is_default"},
			},
		},
	}
}

func dataSourceNsxtVpcConnectivityProfileRead(d *schema.ResourceData, m interface{}) error {
	if isPolicyGlobalManager(m) {
		return dataSourceGMVpcConnectivityProfileRead(d, m)
	}
	connector := getPolicyConnector(m)
	// Using deprecated API because GetOk is not behaving as expected when is_default = "false".
	// It does not return true for a key that's explicitly set to false.
	value, defaultOK := d.GetOkExists("is_default")
	if defaultOK {
		query := make(map[string]string)
		query["is_default"] = strconv.FormatBool(value.(bool))
		_, err := policyDataSourceReadWithCustomField(d, connector, getSessionContext(d, m), "VpcConnectivityProfile", query)
		return err
	}

	objID := d.Get("id").(string)
	if obj, ok := cacheAwareDataSourceReadByID[model.VpcConnectivityProfile](d, m, connector, objID, resourceTypeVpcConnectivityProfile, model.VpcConnectivityProfileBindingType()); ok {
		d.Set("is_default", obj.IsDefault)
		return nil
	}

	obj, err := policyDataSourceResourceRead(d, connector, getSessionContext(d, m), "VpcConnectivityProfile", nil)
	if err != nil {
		return err
	}

	converter := bindings.NewTypeConverter()
	dataValue, errors := converter.ConvertToGolang(obj, model.VpcConnectivityProfileBindingType())
	if len(errors) > 0 {
		return errors[0]
	}

	vpcConProfile := dataValue.(model.VpcConnectivityProfile)
	d.Set("is_default", vpcConProfile.IsDefault)
	return nil
}

func dataSourceGMVpcConnectivityProfileRead(d *schema.ResourceData, m interface{}) error {
	ctx := getSessionContext(d, m)
	client := cliVpcConnectivityProfilesClient(ctx, getPolicyConnector(m))
	if client == nil {
		return policyResourceNotSupportedError()
	}
	list := func(cursor *string) ([]model.VpcConnectivityProfile, *string, error) {
		page, err := client.List(defaultOrgID, ctx.ProjectID, cursor, nil, nil, nil, nil, nil)
		return page.Results, page.Cursor, err
	}
	obj, err := lookupPolicyObjectWithDefault(d, "VpcConnectivityProfile",
		func(id string) (model.VpcConnectivityProfile, error) {
			return client.Get(defaultOrgID, ctx.ProjectID, id)
		},
		list, func(item model.VpcConnectivityProfile) *string { return item.DisplayName },
		func(item model.VpcConnectivityProfile) *bool { return item.IsDefault })
	if err != nil {
		return err
	}
	if err := d.Set("is_default", obj.IsDefault); err != nil {
		return err
	}
	return setLookupResult(d, obj.Id, obj.DisplayName, obj.Description, obj.Path)
}
