// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package nsxt

import (
	"fmt"

	"github.com/vmware/vsphere-automation-sdk-go/runtime/protocol/client"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	tier0_localeservices "github.com/vmware/terraform-provider-nsxt/api/infra/tier_0s"
	utl "github.com/vmware/terraform-provider-nsxt/api/utl"
	"github.com/vmware/vsphere-automation-sdk-go/runtime/bindings"
	"github.com/vmware/vsphere-automation-sdk-go/services/nsxt/model"
)

var cliTier0LocaleServicesClient = tier0_localeservices.NewLocaleServicesClient

func dataSourceNsxtPolicyTier0Gateway() *schema.Resource {
	return &schema.Resource{
		Read: dataSourceNsxtPolicyTier0GatewayRead,

		Schema: map[string]*schema.Schema{
			"discovered_site_id": discoveredSiteSchema(),
			"id":                 getDataSourceIDSchema(),
			"display_name":       getDataSourceDisplayNameSchema(),
			"description":        getDataSourceDescriptionSchema(),
			"path":               getPathSchema(),
			"edge_cluster_path": {
				Type:         schema.TypeString,
				Description:  "The path of the edge cluster connected to this Tier0 gateway",
				Optional:     true,
				Computed:     true,
				ValidateFunc: validatePolicyPath(),
			},
			"context":    getContextSchemaWithSpec(utl.SessionContextSpec{FromGlobal: true}),
			"vrf_config": getPolicyVRFConfigSchema(),
		},
	}
}

func dataSourceNsxtPolicyTier0GatewayRead(d *schema.ResourceData, m interface{}) error {
	if site := d.Get("discovered_site_id").(string); site != "" {
		if _, ok := d.GetOk("context"); ok {
			return fmt.Errorf("context cannot be used with discovered_site_id")
		}

		connector, err := discoveredSiteConnector(m, site)
		if err != nil {
			return err
		}
		objects := cliTier0sClient(utl.SessionContext{ClientType: utl.Local}, connector)
		obj, err := lookupPolicyObject(d, "Tier0", objects.Get,
			func(cursor *string) ([]model.Tier0, *string, error) {
				page, err := objects.List(cursor, nil, nil, nil, nil, nil, nil)
				return page.Results, page.Cursor, err
			}, func(item model.Tier0) *string { return item.DisplayName })
		if err != nil {
			return err
		}
		d.Set("edge_cluster_path", "")
		return setLookupResult(d, obj.Id, obj.DisplayName, obj.Description, obj.Path)
	}
	connector := getPolicyConnector(m)
	obj, err := policyDataSourceResourceRead(d, connector, getSessionContext(d, m), "Tier0", nil)
	if err != nil {
		return err
	}

	// Single edge cluster is not informative for global manager
	if isPolicyGlobalManager(m) {
		d.Set("edge_cluster_path", "")
	} else {
		converter := bindings.NewTypeConverter()
		dataValue, errors := converter.ConvertToGolang(obj, model.Tier0BindingType())
		if len(errors) > 0 {
			return errors[0]
		}
		gw := dataValue.(model.Tier0)
		err := resourceNsxtPolicyTier0GatewayReadEdgeCluster(getSessionContext(d, m), d, connector)
		if err != nil {
			return fmt.Errorf("failed to get Tier0 %s locale-services: %v", *gw.Id, err)
		}
		err = setPolicyVRFConfigInSchema(d, gw.VrfConfig)
		if err != nil {
			return err
		}
	}
	return nil
}

func getPolicyTier0GatewayLocaleServiceEntry(context utl.SessionContext, gwID string, connector client.Connector) (*model.LocaleServices, error) {
	// Get the locale services of this Tier1 for the edge-cluster id
	client := cliTier0LocaleServicesClient(context, connector)
	obj, err := client.Get(gwID, defaultPolicyLocaleServiceID)
	if err == nil {
		return &obj, nil
	}

	// No locale-service with the default ID
	// List all the locale services
	objList, errList := listPolicyTier0GatewayLocaleServices(context, connector, gwID)
	if errList != nil {
		return nil, fmt.Errorf("Error while reading Tier1 %v locale-services: %v", gwID, err)
	}
	for _, objInList := range objList {
		// Find the one with the edge cluster path
		if objInList.EdgeClusterPath != nil {
			return &objInList, nil
		}
	}
	// No locale service with edge cluster path found.
	// Return any of the locale services (To avoid creating a new one)
	for _, objInList := range objList {
		return &objInList, nil
	}

	// No locale service with edge cluster path found
	return nil, nil
}

func resourceNsxtPolicyTier0GatewayReadEdgeCluster(context utl.SessionContext, d *schema.ResourceData, connector client.Connector) error {
	// Get the locale services of this Tier1 for the edge-cluster id
	obj, err := getPolicyTier0GatewayLocaleServiceEntry(context, d.Id(), connector)
	if err != nil || obj == nil {
		// No locale-service found
		return nil
	}
	if obj.EdgeClusterPath != nil {
		d.Set("edge_cluster_path", obj.EdgeClusterPath)
		return nil
	}
	// No edge cluster found
	return nil
}
