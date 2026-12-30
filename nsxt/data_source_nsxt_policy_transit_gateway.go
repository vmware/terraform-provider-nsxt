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

func dataSourceNsxtPolicyTransitGateway() *schema.Resource {
	return &schema.Resource{
		Read: dataSourceNsxtPolicyTransitGatewayRead,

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

func dataSourceNsxtPolicyTransitGatewayRead(d *schema.ResourceData, m interface{}) error {
	if isPolicyGlobalManager(m) {
		return dataSourceGMTransitGatewayRead(d, m)
	}
	// Using deprecated API because GetOk is not behaving as expected when is_default = "false".
	// It does not return true for a key that's explicitly set to false.
	value, defaultOK := d.GetOkExists("is_default")

	if defaultOK {
		query := make(map[string]string)
		query["is_default"] = strconv.FormatBool(value.(bool))
		_, err := policyDataSourceReadWithCustomField(d, getPolicyConnector(m), getSessionContext(d, m), "TransitGateway", query)
		return err
	}

	connector := getPolicyConnector(m)
	objID := d.Get("id").(string)

	if obj, ok := cacheAwareDataSourceReadByID[model.TransitGateway](d, m, connector, objID, resourceTypeTransitGateway, model.TransitGatewayBindingType()); ok {
		d.Set("is_default", obj.IsDefault)
		return nil
	}

	obj, err := policyDataSourceResourceRead(d, connector, getSessionContext(d, m), "TransitGateway", nil)
	if err != nil {
		return err
	}
	converter := bindings.NewTypeConverter()
	dataValue, errors := converter.ConvertToGolang(obj, model.TransitGatewayBindingType())
	if len(errors) > 0 {
		return errors[0]
	}
	tgw := dataValue.(model.TransitGateway)

	d.Set("is_default", tgw.IsDefault)
	return nil
}

func dataSourceGMTransitGatewayRead(d *schema.ResourceData, m interface{}) error {
	ctx := getSessionContext(d, m)
	client := cliTransitGatewaysClient(ctx, getPolicyConnector(m))
	if client == nil {
		return policyResourceNotSupportedError()
	}
	list := func(cursor *string) ([]model.TransitGateway, *string, error) {
		page, err := client.List(defaultOrgID, ctx.ProjectID, cursor, nil, nil, nil, nil, nil)
		return page.Results, page.Cursor, err
	}
	obj, err := lookupPolicyObjectWithDefault(d, "TransitGateway",
		func(id string) (model.TransitGateway, error) { return client.Get(defaultOrgID, ctx.ProjectID, id) },
		list, func(item model.TransitGateway) *string { return item.DisplayName },
		func(item model.TransitGateway) *bool { return item.IsDefault })
	if err != nil {
		return err
	}
	if err := d.Set("is_default", obj.IsDefault); err != nil {
		return err
	}
	return setLookupResult(d, obj.Id, obj.DisplayName, obj.Description, obj.Path)
}
