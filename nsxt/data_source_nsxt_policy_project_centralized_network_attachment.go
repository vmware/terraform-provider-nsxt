// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package nsxt

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/vmware/vsphere-automation-sdk-go/services/nsxt/model"
	"github.com/vmware/vsphere-automation-sdk-go/services/nsxt/orgs/projects"
)

func dataSourceNsxtPolicyProjectCentralizedNetworkAttachment() *schema.Resource {
	return &schema.Resource{
		Read: dataSourceNsxtPolicyProjectCentralizedNetworkAttachmentRead,

		Schema: map[string]*schema.Schema{
			"id":           getDataSourceIDSchema(),
			"display_name": getDataSourceDisplayNameSchema(),
			"description":  getDataSourceDescriptionSchema(),
			"path":         getPathSchema(),
			"context":      getContextSchemaExtended(true, false, false, true),
		},
	}
}

func dataSourceNsxtPolicyProjectCentralizedNetworkAttachmentRead(d *schema.ResourceData, m interface{}) error {
	connector := getPolicyConnector(m)
	ctx := getSessionContext(d, m)
	if isPolicyGlobalManager(m) {
		if ctx.ProjectID == "" {
			return fmt.Errorf("Global Manager centralized network attachment lookup requires a project ID")
		}
		client := projects.NewCentralizedNetworkAttachmentsClient(connector)
		obj, err := lookupPolicyObject(d, "CentralizedNetworkAttachment",
			func(id string) (model.CentralizedNetworkAttachment, error) {
				return client.Get(defaultOrgID, ctx.ProjectID, id)
			}, func(cursor *string) ([]model.CentralizedNetworkAttachment, *string, error) {
				page, err := client.List(defaultOrgID, ctx.ProjectID, cursor, nil, nil, nil, nil, nil, nil)
				return page.Results, page.Cursor, err
			}, func(item model.CentralizedNetworkAttachment) *string { return item.DisplayName })
		if err != nil {
			return err
		}
		return setLookupResult(d, obj.Id, obj.DisplayName, obj.Description, obj.Path)
	}
	_, err := policyDataSourceResourceRead(d, connector, ctx, "CentralizedNetworkAttachment", nil)
	if err != nil {
		return err
	}

	return nil
}
