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

func dataSourceNsxtVpcServiceProfile() *schema.Resource {
	return &schema.Resource{
		Read: dataSourceNsxtVpcServiceProfileRead,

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

func dataSourceNsxtVpcServiceProfileRead(d *schema.ResourceData, m interface{}) error {
	connector := getPolicyConnector(m)
	if isPolicyGlobalManager(m) {
		ctx := getSessionContext(d, m)
		client := cliVpcServiceProfilesClient(ctx, connector)
		if client == nil {
			return policyResourceNotSupportedError()
		}
		profile, err := lookupPolicyObjectWithDefault(d, "VpcServiceProfile",
			func(id string) (model.VpcServiceProfile, error) {
				return client.Get(defaultOrgID, ctx.ProjectID, id)
			},
			func(cursor *string) ([]model.VpcServiceProfile, *string, error) {
				page, err := client.List(defaultOrgID, ctx.ProjectID, cursor, nil, nil, nil, nil, nil)
				return page.Results, page.Cursor, err
			},
			func(item model.VpcServiceProfile) *string { return item.DisplayName },
			func(item model.VpcServiceProfile) *bool { return item.IsDefault })
		if err != nil {
			return err
		}
		if err := d.Set("is_default", profile.IsDefault); err != nil {
			return err
		}
		return setLookupResult(d, profile.Id, profile.DisplayName, profile.Description, profile.Path)
	}

	// Using deprecated API because GetOk is not behaving as expected when is_default = "false".
	// It does not return true for a key that's explicitly set to false.
	value, defaultOK := d.GetOkExists("is_default")
	if defaultOK {
		query := make(map[string]string)
		query["is_default"] = strconv.FormatBool(value.(bool))
		_, err := policyDataSourceReadWithCustomField(d, connector, getSessionContext(d, m), "VpcServiceProfile", query)
		return err
	}

	objID := d.Get("id").(string)
	if obj, ok := cacheAwareDataSourceReadByID[model.VpcServiceProfile](d, m, connector, objID, resourceTypeVpcServiceProfile, model.VpcServiceProfileBindingType()); ok {
		d.Set("is_default", obj.IsDefault)
		return nil
	}

	obj, err := policyDataSourceResourceRead(d, connector, getSessionContext(d, m), "VpcServiceProfile", nil)
	if err != nil {
		return err
	}
	converter := bindings.NewTypeConverter()
	dataValue, errors := converter.ConvertToGolang(obj, model.VpcServiceProfileBindingType())
	if len(errors) > 0 {
		return errors[0]
	}
	vpcSvcProfile := dataValue.(model.VpcServiceProfile)
	d.Set("is_default", vpcSvcProfile.IsDefault)
	return nil
}
