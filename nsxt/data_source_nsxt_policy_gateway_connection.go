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

func dataSourceNsxtPolicyGatewayConnection() *schema.Resource {
	return &schema.Resource{
		Read: dataSourceNsxtPolicyGatewayConnectionRead,

		Schema: map[string]*schema.Schema{
			"discovered_site_id": discoveredSiteSchema(),
			"id":                 getDataSourceIDSchema(),
			"tier0_path":         getPolicyPathSchema(false, false, "Tier0 Gateway path"),
			"path":               getPathSchema(),
			"display_name":       getDataSourceDisplayNameSchema(),
			"description":        getDescriptionSchema(),
		},
	}
}

// Use the GM SDK for global connections and the site-specific REST connector
// with the local SDK binding for objects discovered from a Local Manager.
func connectionLookupClient(m interface{}, site string) (utl.SessionContext, client.Connector, error) {
	if site == "" {
		return utl.SessionContext{ClientType: utl.Global}, getPolicyConnector(m), nil
	}
	connector, err := discoveredSiteConnector(m, site)
	return utl.SessionContext{ClientType: utl.Local}, connector, err
}

func dataSourceNsxtPolicyGatewayConnectionRead(d *schema.ResourceData, m interface{}) error {
	site := d.Get("discovered_site_id").(string)
	if site != "" || isPolicyGlobalManager(m) {
		gwPath := d.Get("tier0_path").(string)
		matches := func(item model.GatewayConnection) bool {
			return gwPath == "" || (item.Tier0Path != nil && *item.Tier0Path == gwPath)
		}

		ctx, connector, err := connectionLookupClient(m, site)
		if err != nil {
			return err
		}
		objects := cliGatewayConnectionsClient(ctx, connector)
		obj, err := lookupPolicyObject(d, "GatewayConnection", objects.Get,
			func(cursor *string) ([]model.GatewayConnection, *string, error) {
				page, err := objects.List(cursor, nil, nil, nil, nil, nil)
				return page.Results, page.Cursor, err
			}, func(item model.GatewayConnection) *string {
				if !matches(item) {
					return nil
				}
				return item.DisplayName
			})
		if err != nil {
			return err
		}
		if !matches(obj) {
			return fmt.Errorf("gateway connection does not match tier0_path")
		}
		return setLookupResult(d, obj.Id, obj.DisplayName, obj.Description, obj.Path)
	}
	connector := getPolicyConnector(m)

	gwPath := d.Get("tier0_path").(string)
	query := make(map[string]string)
	if len(gwPath) > 0 {
		query["tier0_path"] = escapeSpecialCharacters(gwPath)
	}
	_, err := policyDataSourceResourceReadWithValidation(d, connector, getSessionContext(d, m), "GatewayConnection", query, false)
	if err != nil {
		return err
	}

	return nil
}
