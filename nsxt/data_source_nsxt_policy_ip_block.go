// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package nsxt

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	utl "github.com/vmware/terraform-provider-nsxt/api/utl"
	"github.com/vmware/vsphere-automation-sdk-go/runtime/protocol/client"
	"github.com/vmware/vsphere-automation-sdk-go/services/nsxt/model"
)

func dataSourceNsxtPolicyIPBlock() *schema.Resource {
	fields := ipamLookupSchema()
	fields["ip_address_type"] = &schema.Schema{
		Type:        schema.TypeString,
		Computed:    true,
		Description: "IP address type for the block as reported by NSX (IPV4 or IPV6).",
	}
	return &schema.Resource{Read: dataSourceNsxtPolicyIPBlockRead, Schema: fields}
}

func dataSourceNsxtPolicyIPBlockQuota() *schema.Resource {
	return &schema.Resource{Read: dataSourceNsxtPolicyIPBlockQuotaRead, Schema: ipamLookupSchema()}
}

func ipamLookupSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"discovered_site_id": discoveredSiteSchema(),
		"id":                 getDataSourceIDSchema(),
		"display_name":       getDataSourceDisplayNameSchema(),
		"description":        getDataSourceDescriptionSchema(),
		"path":               getPathSchema(),
		"context":            getContextSchema(false, false, false),
	}
}

func ipamLookupContext(d *schema.ResourceData, m interface{}) (utl.SessionContext, client.Connector, error) {
	ctx := getSessionContext(d, m)
	var connector client.Connector
	if site := d.Get("discovered_site_id").(string); site != "" {
		if ctx.ClientType != utl.Global {
			return ctx, nil, fmt.Errorf("discovered_site_id requires Global Manager without a project context")
		}
		var err error
		connector, err = discoveredSiteConnector(m, site)
		if err != nil {
			return ctx, nil, err
		}
		ctx.ClientType = utl.Local
	} else {
		connector = getPolicyConnector(m)
	}
	return ctx, connector, nil
}

func dataSourceNsxtPolicyIPBlockQuotaRead(d *schema.ResourceData, m interface{}) error {
	ctx, connector, err := ipamLookupContext(d, m)
	if err != nil {
		return err
	}
	limits := cliLimitsClient(ctx, connector)
	if limits == nil {
		return policyResourceNotSupportedError()
	}
	obj, err := lookupPolicyObject(d, "Limit", limits.Get, func(cursor *string) ([]model.Limit, *string, error) {
		page, err := limits.List(cursor, nil, nil, nil, nil, nil)
		return page.Results, page.Cursor, err
	}, func(item model.Limit) *string { return item.DisplayName })
	if err != nil {
		return err
	}
	return setLookupResult(d, obj.Id, obj.DisplayName, obj.Description, obj.Path)
}

func dataSourceNsxtPolicyIPBlockRead(d *schema.ResourceData, m interface{}) error {
	ctx, connector, err := ipamLookupContext(d, m)
	if err != nil {
		return err
	}
	client := cliIpBlocksClient(ctx, connector)
	if client == nil {
		return policyResourceNotSupportedError()
	}

	obj, err := lookupPolicyObject(d, "IpAddressBlock",
		func(id string) (model.IpAddressBlock, error) { return client.Get(id, nil) },
		func(cursor *string) ([]model.IpAddressBlock, *string, error) {
			page, err := client.List(cursor, nil, nil, nil, nil, nil)
			return page.Results, page.Cursor, err
		}, func(item model.IpAddressBlock) *string { return item.DisplayName })
	if err != nil {
		return err
	}
	if err = setLookupResult(d, obj.Id, obj.DisplayName, obj.Description, obj.Path); err != nil {
		return err
	}
	if obj.IpAddressType != nil {
		d.Set("ip_address_type", *obj.IpAddressType)
	}
	return nil
}
