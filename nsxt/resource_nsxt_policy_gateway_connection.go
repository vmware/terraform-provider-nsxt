// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package nsxt

import (
	"fmt"
	"log"
	"reflect"
	"regexp"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/vmware/vsphere-automation-sdk-go/runtime/protocol/client"
	"github.com/vmware/vsphere-automation-sdk-go/services/nsxt/model"

	"github.com/vmware/terraform-provider-nsxt/api/infra"
	utl "github.com/vmware/terraform-provider-nsxt/api/utl"
	"github.com/vmware/terraform-provider-nsxt/nsxt/metadata"
)

var cliGatewayConnectionsClient = infra.NewGatewayConnectionsClient

func policySpanPathSchema() *metadata.ExtendedSchema {
	return &metadata.ExtendedSchema{
		Schema: schema.Schema{
			Type:         schema.TypeString,
			Optional:     true,
			Computed:     true,
			Description:  "Path of the Global Manager policy span for this resource",
			ValidateFunc: validation.StringMatch(regexp.MustCompile(`^/global-infra/policy-spans/[^/\s?#]+$`), "expected /global-infra/policy-spans/{id}"),
		},
		Metadata: metadata.Metadata{SchemaType: "string", SdkFieldName: "PolicySpanPath", OmitIfEmpty: true},
	}
}

var gatewayConnectionSchema = map[string]*metadata.ExtendedSchema{
	"nsx_id":       metadata.GetExtendedSchema(getNsxIDSchema()),
	"path":         metadata.GetExtendedSchema(getPathSchema()),
	"display_name": metadata.GetExtendedSchema(getDisplayNameSchema()),
	"description":  metadata.GetExtendedSchema(getDescriptionSchema()),
	"revision":     metadata.GetExtendedSchema(getRevisionSchema()),
	"tag":          metadata.GetExtendedSchema(getTagsSchema()),
	"advertise_outbound_route_filters": {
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
			Optional: true,
		},
		Metadata: metadata.Metadata{
			SchemaType:   "list",
			SdkFieldName: "AdvertiseOutboundRouteFilters",
		},
	},
	"aggregate_routes": {
		Schema: schema.Schema{
			Type: schema.TypeList,
			Elem: &metadata.ExtendedSchema{
				Schema: schema.Schema{
					Type: schema.TypeString,
				},
				Metadata: metadata.Metadata{
					SchemaType: "string",
				},
			},
			Optional: true,
		},
		Metadata: metadata.Metadata{
			SchemaType:   "list",
			SdkFieldName: "AggregateRoutes",
		},
	},
	"policy_span_path": policySpanPathSchema(),
	"tier0_path": {
		Schema: schema.Schema{
			Type:         schema.TypeString,
			ValidateFunc: validatePolicyPath(),
			Required:     true,
		},
		Metadata: metadata.Metadata{
			SchemaType:   "string",
			SdkFieldName: "Tier0Path",
		},
	},
	"inbound_remote_networks": {
		Schema: schema.Schema{
			Type: schema.TypeList,
			Elem: &metadata.ExtendedSchema{
				Schema: schema.Schema{
					Type: schema.TypeString,
				},
				Metadata: metadata.Metadata{
					SchemaType: "string",
				},
			},
			Optional: true,
		},
		Metadata: metadata.Metadata{
			SchemaType:          "list",
			SdkFieldName:        "InboundRemoteNetworks",
			IntroducedInVersion: "9.1.0",
		},
	},
	"advertise_outbound_networks": {
		Schema: schema.Schema{
			Type:     schema.TypeList,
			MaxItems: 1,
			Elem: &metadata.ExtendedResource{
				Schema: map[string]*metadata.ExtendedSchema{
					"allow_external_blocks": {
						Schema: schema.Schema{
							Type: schema.TypeList,
							Elem: &metadata.ExtendedSchema{
								Schema: schema.Schema{
									Type: schema.TypeString,
								},
								Metadata: metadata.Metadata{
									SchemaType: "string",
								},
							},
							Optional: true,
						},
						Metadata: metadata.Metadata{
							SchemaType:   "list",
							SdkFieldName: "AllowExternalBlocks",
						},
					},
					"allow_private": {
						Schema: schema.Schema{
							Type:     schema.TypeBool,
							Optional: true,
							Default:  false,
						},
						Metadata: metadata.Metadata{
							SchemaType:   "bool",
							SdkFieldName: "AllowPrivate",
						},
					},
				},
			},
			Optional: true,
		},
		Metadata: metadata.Metadata{
			SchemaType:          "struct",
			SdkFieldName:        "AdvertiseOutboundNetworks",
			IntroducedInVersion: "9.1.0",
			ReflectType:         reflect.TypeOf(model.ProviderAdvertiseOutBoundNetworks{}),
		},
	},
	"nat_config": {
		Schema: schema.Schema{
			Type:     schema.TypeList,
			MaxItems: 1,
			Elem: &metadata.ExtendedResource{
				Schema: map[string]*metadata.ExtendedSchema{
					"enable_snat": {
						Schema: schema.Schema{
							Type:     schema.TypeBool,
							Optional: true,
							Default:  false,
						},
						Metadata: metadata.Metadata{
							SchemaType:   "bool",
							SdkFieldName: "EnableSnat",
						},
					},
					"ip_block": {
						Schema: schema.Schema{
							Type:     schema.TypeString,
							Optional: true,
						},
						Metadata: metadata.Metadata{
							SchemaType:   "string",
							SdkFieldName: "IpBlock",
						},
					},
					"logging_enabled": {
						Schema: schema.Schema{
							Type:     schema.TypeBool,
							Optional: true,
						},
						Metadata: metadata.Metadata{
							SchemaType:   "bool",
							SdkFieldName: "LoggingEnabled",
						},
					},
				},
			},
			Optional: true,
		},
		Metadata: metadata.Metadata{
			SchemaType:          "struct",
			SdkFieldName:        "NatConfig",
			IntroducedInVersion: "9.1.0",
			ReflectType:         reflect.TypeOf(model.ProviderNatConfig{}),
		},
	},
}

var gatewayConnectionPathExample = "/infra/gateway-connections/[connection] or /global-infra/gateway-connections/[connection]"

func resourceNsxtPolicyGatewayConnection() *schema.Resource {
	return &schema.Resource{
		Create: resourceNsxtPolicyGatewayConnectionCreate,
		Read:   resourceNsxtPolicyGatewayConnectionRead,
		Update: resourceNsxtPolicyGatewayConnectionUpdate,
		Delete: resourceNsxtPolicyGatewayConnectionDelete,
		Importer: &schema.ResourceImporter{
			State: getPolicyPathResourceImporter(gatewayConnectionPathExample),
		},
		Schema: metadata.GetSchemaFromExtendedSchema(gatewayConnectionSchema),
	}
}

func resourceNsxtPolicyGatewayConnectionExists(id string, connector client.Connector, isGlobalManager bool) (bool, error) {
	var err error

	sessionContext := utl.SessionContext{ClientType: utl.Local}
	if isGlobalManager {
		sessionContext.ClientType = utl.Global
	}
	client := cliGatewayConnectionsClient(sessionContext, connector)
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

// fields maps the Terraform attributes of a span-aware resource to its SDK model.
func applySpanAwareSchema(d *schema.ResourceData, m interface{}, obj any, fields map[string]*metadata.ExtendedSchema) error {
	if err := validatePolicySpanManager(d, m); err != nil {
		return err
	}
	return metadata.SchemaToStruct(reflect.ValueOf(obj).Elem(), d, fields, "", nil)
}

func validatePolicySpanManager(d *schema.ResourceData, m interface{}) error {
	if _, ok := d.GetOk("policy_span_path"); ok && (!isPolicyGlobalManager(m) || !m.(nsxtClients).supportsFNS()) {
		return fmt.Errorf("policy_span_path requires Global Manager 9.2 or later")
	}
	return nil
}

func resourceNsxtPolicyGatewayConnectionCreate(d *schema.ResourceData, m interface{}) error {

	connector := getPolicyConnector(m)

	id, err := getOrGenerateID(d, m, resourceNsxtPolicyGatewayConnectionExists)
	if err != nil {
		return err
	}

	displayName := d.Get("display_name").(string)
	description := d.Get("description").(string)
	tags := getPolicyTagsFromSchema(d)

	obj := model.GatewayConnection{
		DisplayName: &displayName,
		Description: &description,
		Tags:        tags,
	}

	if err := applySpanAwareSchema(d, m, &obj, gatewayConnectionSchema); err != nil {
		return err
	}

	log.Printf("[INFO] Creating GatewayConnection with ID %s", id)

	sessionContext := getSessionContext(d, m)
	client := cliGatewayConnectionsClient(sessionContext, connector)
	if client == nil {
		return fmt.Errorf("unsupported client type")
	}
	err = client.Patch(id, obj)
	if err != nil {
		return handleCreateError("GatewayConnection", id, err)
	}
	d.SetId(id)
	d.Set("nsx_id", id)

	return resourceNsxtPolicyGatewayConnectionRead(d, m)
}

func resourceNsxtPolicyGatewayConnectionRead(d *schema.ResourceData, m interface{}) error {
	connector := getPolicyConnector(m)

	id := d.Id()
	if id == "" {
		return fmt.Errorf("Error obtaining GatewayConnection ID")
	}

	sessionContext := getSessionContext(d, m)
	client := cliGatewayConnectionsClient(sessionContext, connector)
	if client == nil {
		return fmt.Errorf("unsupported client type")
	}

	obj, err := client.Get(id)
	if err != nil {
		return handleReadError(d, "GatewayConnection", id, err)
	}

	setPolicyTagsInSchema(d, obj.Tags)
	d.Set("nsx_id", id)
	d.Set("display_name", obj.DisplayName)
	d.Set("description", obj.Description)
	d.Set("revision", obj.Revision)
	d.Set("path", obj.Path)

	elem := reflect.ValueOf(&obj).Elem()
	return metadata.StructToSchema(elem, d, gatewayConnectionSchema, "", nil)
}

func resourceNsxtPolicyGatewayConnectionUpdate(d *schema.ResourceData, m interface{}) error {

	connector := getPolicyConnector(m)

	id := d.Id()
	if id == "" {
		return fmt.Errorf("Error obtaining GatewayConnection ID")
	}

	description := d.Get("description").(string)
	displayName := d.Get("display_name").(string)
	tags := getPolicyTagsFromSchema(d)

	revision := int64(d.Get("revision").(int))

	obj := model.GatewayConnection{
		DisplayName: &displayName,
		Description: &description,
		Tags:        tags,
		Revision:    &revision,
	}

	if err := applySpanAwareSchema(d, m, &obj, gatewayConnectionSchema); err != nil {
		return err
	}
	sessionContext := getSessionContext(d, m)
	client := cliGatewayConnectionsClient(sessionContext, connector)
	if client == nil {
		return fmt.Errorf("unsupported client type")
	}
	_, err := client.Update(id, obj)
	if err != nil {
		return handleUpdateError("GatewayConnection", id, err)
	}

	return resourceNsxtPolicyGatewayConnectionRead(d, m)
}

func resourceNsxtPolicyGatewayConnectionDelete(d *schema.ResourceData, m interface{}) error {
	id := d.Id()
	if id == "" {
		return fmt.Errorf("Error obtaining GatewayConnection ID")
	}

	connector := getPolicyConnector(m)

	sessionContext := getSessionContext(d, m)
	client := cliGatewayConnectionsClient(sessionContext, connector)
	if client == nil {
		return fmt.Errorf("unsupported client type")
	}
	err := client.Delete(id)

	if err != nil {
		return handleDeleteError("GatewayConnection", id, err)
	}

	return nil
}
