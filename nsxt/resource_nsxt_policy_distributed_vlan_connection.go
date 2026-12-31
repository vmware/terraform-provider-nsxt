// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package nsxt

import (
	"context"
	"fmt"
	"log"
	"reflect"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/vmware/vsphere-automation-sdk-go/runtime/protocol/client"
	"github.com/vmware/vsphere-automation-sdk-go/services/nsxt/model"

	"github.com/vmware/terraform-provider-nsxt/api/infra"
	utl "github.com/vmware/terraform-provider-nsxt/api/utl"
	"github.com/vmware/terraform-provider-nsxt/nsxt/metadata"
)

var cliDistributedVlanConnectionsClient = infra.NewDistributedVlanConnectionsClient

var distributedVlanConnectionSchema = map[string]*metadata.ExtendedSchema{
	"policy_span_path": policySpanPathSchema(),
	"nsx_id":           metadata.GetExtendedSchema(getNsxIDSchema()),
	"path":             metadata.GetExtendedSchema(getPathSchema()),
	"display_name":     metadata.GetExtendedSchema(getDisplayNameSchema()),
	"description":      metadata.GetExtendedSchema(getDescriptionSchema()),
	"revision":         metadata.GetExtendedSchema(getRevisionSchema()),
	"tag":              metadata.GetExtendedSchema(getTagsSchema()),
	"vlan_id": {
		Schema: schema.Schema{
			Type:     schema.TypeInt,
			Required: true,
		},
		Metadata: metadata.Metadata{
			SchemaType:   "int",
			SdkFieldName: "VlanId",
		},
	},
	"subnet_extension_connection": {
		Schema: schema.Schema{
			Type:         schema.TypeString,
			Optional:     true,
			Description:  "Controls the connectivity mode for VPC Subnets referencing this distributed VLAN connection. This can be one of DISABLED/ENABLED_L2/ENABLED_L2_AND_L3.",
			ValidateFunc: validateSubnetExtensionConnection(),
			Default:      "DISABLED",
		},
		Metadata: metadata.Metadata{
			IntroducedInVersion: "9.1.0",
			SchemaType:          "string",
			SdkFieldName:        "SubnetExtensionConnection",
		},
	},
	"associated_ip_block_paths": {
		Schema: schema.Schema{
			Type: schema.TypeList,
			Elem: &metadata.ExtendedSchema{
				Schema: schema.Schema{
					Type:         schema.TypeString,
					ValidateFunc: validatePolicyPath(),
				},
				Metadata: metadata.Metadata{
					SchemaType: "string",
				},
			},
			Optional:    true,
			Description: "List of IP address block(s) that are associated with the distributed vlan connection.",
		},
		Metadata: metadata.Metadata{
			IntroducedInVersion: "9.1.0",
			SchemaType:          "list",
			SdkFieldName:        "AssociatedIpBlockPaths",
		},
	},
	"gateway_addresses": {
		Schema: schema.Schema{
			Type: schema.TypeList,
			Elem: &metadata.ExtendedSchema{
				Schema: schema.Schema{
					Type:         schema.TypeString,
					ValidateFunc: validateIPCidr(),
				},
				Metadata: metadata.Metadata{
					SchemaType: "string",
				},
			},
			Optional: true,
		},
		Metadata: metadata.Metadata{
			SchemaType:   "list",
			SdkFieldName: "GatewayAddresses",
		},
	},
}

const distributedVlanConnectionPathExample = "/infra/distributed-vlan-connections/[connection] or /global-infra/distributed-vlan-connections/[connection]"

func resourceNsxtPolicyDistributedVlanConnection() *schema.Resource {
	return &schema.Resource{
		Create: resourceNsxtPolicyDistributedVlanConnectionCreate,
		Read:   resourceNsxtPolicyDistributedVlanConnectionRead,
		Update: resourceNsxtPolicyDistributedVlanConnectionUpdate,
		Delete: resourceNsxtPolicyDistributedVlanConnectionDelete,
		CustomizeDiff: func(_ context.Context, d *schema.ResourceDiff, m interface{}) error {
			if m == nil || !isPolicyGlobalManager(m) || !d.NewValueKnown("subnet_extension_connection") ||
				!d.NewValueKnown("gateway_addresses") {
				return nil
			}
			if d.Get("subnet_extension_connection") == "DISABLED" && len(d.Get("gateway_addresses").([]interface{})) == 0 {
				return fmt.Errorf("Global Manager requires at least one gateway_addresses entry when subnet_extension_connection is DISABLED (the default)")
			}
			return nil
		},
		Importer: &schema.ResourceImporter{
			State: getPolicyPathResourceImporter(distributedVlanConnectionPathExample),
		},
		Schema: metadata.GetSchemaFromExtendedSchema(distributedVlanConnectionSchema),
	}
}

func resourceNsxtPolicyDistributedVlanConnectionExists(id string, connector client.Connector, isGlobalManager bool) (bool, error) {
	var err error

	sessionContext := utl.SessionContext{ClientType: utl.Local}
	if isGlobalManager {
		sessionContext.ClientType = utl.Global
	}
	client := cliDistributedVlanConnectionsClient(sessionContext, connector)
	if client == nil {
		return false, fmt.Errorf("unsupported client type")
	}
	_, err = client.Get(id)
	if err == nil {
		return true, nil
	}

	if isNotFoundError(err) {
		return false, nil
	}

	return false, logAPIError("Error retrieving resource", err)
}

func resourceNsxtPolicyDistributedVlanConnectionCreate(d *schema.ResourceData, m interface{}) error {
	connector := getPolicyConnector(m)

	id, err := getOrGenerateID(d, m, resourceNsxtPolicyDistributedVlanConnectionExists)
	if err != nil {
		return err
	}

	displayName := d.Get("display_name").(string)
	description := d.Get("description").(string)
	tags := getPolicyTagsFromSchema(d)

	obj := model.DistributedVlanConnection{
		DisplayName: &displayName,
		Description: &description,
		Tags:        tags,
	}

	if err := applySpanAwareSchema(d, m, &obj, distributedVlanConnectionSchema); err != nil {
		return err
	}

	log.Printf("[INFO] Creating DistributedVlanConnection with ID %s", id)

	sessionContext := getSessionContext(d, m)
	client := cliDistributedVlanConnectionsClient(sessionContext, connector)
	if client == nil {
		return fmt.Errorf("unsupported client type")
	}
	err = client.Patch(id, obj)
	if err != nil {
		return handleCreateError("DistributedVlanConnection", id, err)
	}
	d.SetId(id)
	d.Set("nsx_id", id)

	return resourceNsxtPolicyDistributedVlanConnectionRead(d, m)
}

func resourceNsxtPolicyDistributedVlanConnectionRead(d *schema.ResourceData, m interface{}) error {
	connector := getPolicyConnector(m)

	id := d.Id()
	if id == "" {
		return fmt.Errorf("Error obtaining DistributedVlanConnection ID")
	}

	sessionContext := getSessionContext(d, m)
	client := cliDistributedVlanConnectionsClient(sessionContext, connector)
	if client == nil {
		return fmt.Errorf("unsupported client type")
	}

	obj, err := client.Get(id)
	if err != nil {
		return handleReadError(d, "DistributedVlanConnection", id, err)
	}

	setPolicyTagsInSchema(d, obj.Tags)
	d.Set("nsx_id", id)
	d.Set("display_name", obj.DisplayName)
	d.Set("description", obj.Description)
	d.Set("revision", obj.Revision)
	d.Set("path", obj.Path)

	elem := reflect.ValueOf(&obj).Elem()
	return metadata.StructToSchema(elem, d, distributedVlanConnectionSchema, "", nil)
}

func resourceNsxtPolicyDistributedVlanConnectionUpdate(d *schema.ResourceData, m interface{}) error {

	connector := getPolicyConnector(m)

	id := d.Id()
	if id == "" {
		return fmt.Errorf("Error obtaining DistributedVlanConnection ID")
	}

	description := d.Get("description").(string)
	displayName := d.Get("display_name").(string)
	tags := getPolicyTagsFromSchema(d)

	revision := int64(d.Get("revision").(int))

	obj := model.DistributedVlanConnection{
		DisplayName: &displayName,
		Description: &description,
		Tags:        tags,
		Revision:    &revision,
	}

	if err := applySpanAwareSchema(d, m, &obj, distributedVlanConnectionSchema); err != nil {
		return err
	}
	sessionContext := getSessionContext(d, m)
	client := cliDistributedVlanConnectionsClient(sessionContext, connector)
	if client == nil {
		return fmt.Errorf("unsupported client type")
	}
	_, err := client.Update(id, obj)
	if err != nil {
		return handleUpdateError("DistributedVlanConnection", id, err)
	}

	return resourceNsxtPolicyDistributedVlanConnectionRead(d, m)
}

func resourceNsxtPolicyDistributedVlanConnectionDelete(d *schema.ResourceData, m interface{}) error {
	id := d.Id()
	if id == "" {
		return fmt.Errorf("Error obtaining DistributedVlanConnection ID")
	}

	connector := getPolicyConnector(m)

	sessionContext := getSessionContext(d, m)
	client := cliDistributedVlanConnectionsClient(sessionContext, connector)
	if client == nil {
		return fmt.Errorf("unsupported client type")
	}
	err := client.Delete(id)

	if err != nil {
		return handleDeleteError("DistributedVlanConnection", id, err)
	}

	return nil
}
