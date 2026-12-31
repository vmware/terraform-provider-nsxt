// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package nsxt

import (
	"context"
	"fmt"
	"log"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/vmware/terraform-provider-nsxt/nsxt/util"
	"github.com/vmware/vsphere-automation-sdk-go/runtime/protocol/client"
	"github.com/vmware/vsphere-automation-sdk-go/services/nsxt/model"

	"github.com/vmware/terraform-provider-nsxt/api/orgs"
	"github.com/vmware/terraform-provider-nsxt/api/orgs/projects"
	utl "github.com/vmware/terraform-provider-nsxt/api/utl"
)

var cliProjectsClient = orgs.NewProjectsClient
var cliVpcSecurityProfilesClient = projects.NewVpcSecurityProfilesClient

func resourceNsxtPolicyProject() *schema.Resource {
	return &schema.Resource{
		Create: resourceNsxtPolicyProjectCreate,
		Read:   resourceNsxtPolicyProjectRead,
		Update: resourceNsxtPolicyProjectUpdate,
		Delete: resourceNsxtPolicyProjectDelete,
		Importer: &schema.ResourceImporter{
			State: schema.ImportStatePassthrough,
		},

		CustomizeDiff: func(ctx context.Context, d *schema.ResourceDiff, m interface{}) error {
			if v, ok := d.GetOk("tier0_gateway_paths"); ok {
				if list, ok := v.([]interface{}); ok && len(list) > 0 {
					if err := ValidateStringListNoDuplicateValues(list, "tier0_gateway_paths"); err != nil {
						return err
					}
				}
			}
			if util.NsxVersionHigherOrEqual("9.1.0") {
				c := m.(nsxtClients)
				raw := d.GetRawConfig()
				newAttr := raw.GetAttr("default_span_path")

				if newAttr.IsNull() && !c.PolicyGlobalManager {
					d.SetNew("default_span_path", c.DefaultSpanPath)
					return nil
				}
			}
			return nil
		},
		Schema: map[string]*schema.Schema{
			"policy_span_path": &policySpanPathSchema().Schema,
			"nsx_id":           getNsxIDSchema(),
			"path":             getPathSchema(),
			"display_name":     getDisplayNameSchema(),
			"description":      getDescriptionSchema(),
			"revision":         getRevisionSchema(),
			"tag":              getTagsSchema(),
			"short_id": {
				Type:         schema.TypeString,
				Optional:     true,
				Computed:     true,
				ValidateFunc: validateID(),
			},
			"site_info": {
				Type: schema.TypeList,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"edge_cluster_paths": {
							Type:     schema.TypeList,
							Elem:     getElemPolicyPathSchemaWithFlags(false, false, false),
							Optional: true,
						},
						"site_path": getElemPolicyPathSchemaWithFlags(true, true, false),
					},
				},
				Optional: true,
				Computed: true,
			},
			// List-level ValidateFunc is not supported for TypeList in SDK v2 (only primitives and TypeMap);
			// duplicate-path checks run in CustomizeDiff via ValidateStringListNoDuplicateValues.
			"tier0_gateway_paths": {
				Type:             schema.TypeList,
				Elem:             getElemPolicyPathSchema(),
				Optional:         true,
				DiffSuppressFunc: diffSuppressStringListOfPathsOrder("tier0_gateway_paths"),
			},
			"activate_default_dfw_rules": {
				Type:     schema.TypeBool,
				Optional: true,
				Computed: true,
			},
			"vc_folder": {
				Type:        schema.TypeBool,
				Description: "Flag to specify whether the DVPGs created for project segments are grouped under a folder on the VC",
				Optional:    true,
			},
			"external_ipv4_blocks": {
				Type:     schema.TypeList,
				Elem:     getElemPolicyPathSchema(),
				Optional: true,
			},
			// IntroducedInVersion: 9.2.0 (enforced in resourceNsxtPolicyProjectPatch / resourceNsxtPolicyProjectRead)
			"ipv6_blocks": {
				Type:        schema.TypeList,
				Elem:        getElemPolicyPathSchema(),
				Optional:    true,
				Description: "Policy paths of external IPv6 blocks for VPCs under this project. Only EXTERNAL visibility IPv6 blocks are supported. Requires NSX 9.2.0 or later.",
			},
			"tgw_external_connections": {
				Type:     schema.TypeList,
				Elem:     getElemPolicyPathSchema(),
				Optional: true,
			},
			"quotas": {
				Type:     schema.TypeList,
				Elem:     getElemPolicyPathSchema(),
				Optional: true,
			},
			"default_security_profile": {
				Type:     schema.TypeList,
				Optional: true,
				MinItems: 1,
				MaxItems: 1,
				Computed: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"north_south_firewall": {
							Type:     schema.TypeList,
							MinItems: 1,
							MaxItems: 1,
							Required: true,
							Elem: &schema.Resource{
								Schema: map[string]*schema.Schema{
									"enabled": {
										Type:        schema.TypeBool,
										Required:    true,
										Description: "Flag that indicates whether north-south firewall (Gateway Firewall) is enabled",
									},
								},
							},
						},
					},
				},
			},
			"default_span_path": {
				Type:         schema.TypeString,
				Description:  "Policy path of the Cluster based default Span object of type NetworkSpan",
				ValidateFunc: validatePolicyPath(),
				Optional:     true,
				Computed:     true,
			},
			"non_default_span_paths": {
				Type:        schema.TypeList,
				Description: "List of non default policy paths of the Span objects of type NetworkSpan",
				MaxItems:    10,
				Optional:    true,
				Elem: &schema.Schema{
					Type:         schema.TypeString,
					ValidateFunc: validatePolicyPath(),
				},
			},
			"zone_external_ids": {
				Type:        schema.TypeList,
				Description: "An array of Zone object's external IDs",
				Optional:    true,
				MinItems:    1,
				Elem: &schema.Schema{
					Type:         schema.TypeString,
					ValidateFunc: validateID(),
				},
			},
			"id_suffix": {
				Type:         schema.TypeString,
				Description:  "Suffix to be appended to the IDs of the project's default objects.",
				Optional:     true,
				ValidateFunc: validation.StringLenBetween(0, 246),
			},
		},
	}
}

func resourceNsxtPolicyProjectExists(id string, connector client.Connector, isGlobalManager bool) (bool, error) {
	var err error
	// For exists check, we use Local client type as default
	sessionContext := utl.SessionContext{ClientType: utl.Local}
	client := cliProjectsClient(sessionContext, connector)
	if client == nil {
		return false, fmt.Errorf("unsupported client type")
	}
	_, err = client.Get(utl.DefaultOrgID, id, nil)

	if err == nil {
		return true, nil
	}

	if isNotFoundError(err) {
		return false, nil
	}

	return false, logAPIError("Error retrieving resource", err)
}

func resourceNsxtPolicyProjectPatch(connector client.Connector, d *schema.ResourceData, m interface{}, id string) error {
	if err := validatePolicySpanManager(d, m); err != nil {
		return err
	}
	if _, configured := d.GetOk("default_security_profile"); configured && isPolicyGlobalManager(m) {
		return fmt.Errorf("default_security_profile is not supported on Global Manager")
	}
	displayName := d.Get("display_name").(string)
	description := d.Get("description").(string)
	tags := getPolicyTagsFromSchema(d)
	shortID := d.Get("short_id").(string)
	siteInfosList := d.Get("site_info").([]interface{})
	var siteInfos []model.SiteInfo
	for _, item := range siteInfosList {
		data := item.(map[string]interface{})
		var edgeClusterPaths []string
		for _, ecp := range data["edge_cluster_paths"].([]interface{}) {
			edgeClusterPaths = append(edgeClusterPaths, ecp.(string))
		}
		sitePath := data["site_path"].(string)
		obj := model.SiteInfo{
			EdgeClusterPaths: edgeClusterPaths,
			SitePath:         &sitePath,
		}
		siteInfos = append(siteInfos, obj)
	}
	tier0s := getStringListFromSchemaList(d, "tier0_gateway_paths")
	activateDefaultDFWRules := d.Get("activate_default_dfw_rules").(bool)
	vcFolder := d.Get("vc_folder").(bool)
	extIpv4BlocksList := getStringListFromSchemaList(d, "external_ipv4_blocks")
	tgwConnectionsList := getStringListFromSchemaList(d, "tgw_external_connections")
	quotasList := getStringListFromSchemaList(d, "quotas")

	obj := model.Project{
		PolicySpanPath:     nullIfEmpty(d.Get("policy_span_path").(string)),
		DisplayName:        &displayName,
		Description:        &description,
		Tags:               tags,
		SiteInfos:          siteInfos,
		Tier0s:             tier0s,
		ExternalIpv4Blocks: extIpv4BlocksList,
	}

	obj.ActivateDefaultDfwRules = &activateDefaultDFWRules

	obj.ExternalIpv4Blocks = extIpv4BlocksList

	obj.TgwExternalConnections = tgwConnectionsList
	obj.VcFolder = &vcFolder
	obj.Limits = quotasList

	if util.NsxVersionHigherOrEqual("9.2.0") {
		obj.Ipv6Blocks = getStringListFromSchemaList(d, "ipv6_blocks")
	}

	if shortID != "" {
		obj.ShortId = &shortID
	}

	if util.NsxVersionHigherOrEqual("9.1.0") {
		var spanReferences []model.SpanReference

		isDefault := true
		defaultSpanPathInterface, isDefaultSet := d.GetOkExists("default_span_path")
		var defaultSpanPath string
		if isDefaultSet {
			defaultSpanPath = defaultSpanPathInterface.(string)
		} else {
			defaultSpanPath = m.(nsxtClients).DefaultSpanPath
		}

		if defaultSpanPath != "" || !isPolicyGlobalManager(m) {
			spanReferences = append(spanReferences, model.SpanReference{
				SpanPath:  &defaultSpanPath,
				IsDefault: &isDefault,
			})
		}

		spanRefs := d.Get("non_default_span_paths").([]interface{})
		for _, spanRef := range spanRefs {
			spanPath := spanRef.(string)
			isDefault := false
			spanReferences = append(spanReferences, model.SpanReference{
				SpanPath:  &spanPath,
				IsDefault: &isDefault,
			})
		}
		zoneExternalIds := interfaceListToStringList(d.Get("zone_external_ids").([]interface{}))

		vpcDeploymentScope := model.VpcDeploymentScope{
			SpanReferences:  spanReferences,
			ZoneExternalIds: zoneExternalIds,
		}
		if !isPolicyGlobalManager(m) || len(spanReferences) > 0 || len(zoneExternalIds) > 0 {
			obj.VpcDeploymentScope = &vpcDeploymentScope
		}

		// Set id_suffix if provided
		if idSuffix := d.Get("id_suffix").(string); idSuffix != "" {
			obj.IdSuffix = &idSuffix
		}
	}

	log.Printf("[INFO] Patching Project with ID %s", id)

	sessionContext := projectSessionContext(d, m)
	client := cliProjectsClient(sessionContext, connector)
	if client == nil {
		return fmt.Errorf("unsupported client type")
	}
	err := client.Patch(utl.DefaultOrgID, id, obj)
	if err != nil {
		return err
	}

	if !isPolicyGlobalManager(m) && d.HasChanges("default_security_profile") {
		err = patchVpcSecurityProfile(d, connector, id)
	}
	return err
}

func getDefaultSpan(connector client.Connector) (string, error) {
	var cursor *string
	// For getDefaultSpan, we use Local client type as default
	sessionContext := utl.SessionContext{ClientType: utl.Local}
	client := cliNetworkSpansClient(sessionContext, connector)
	if client == nil {
		return "", fmt.Errorf("unsupported client type")
	}
	spanList, err := client.List(cursor, nil, nil, nil, nil, nil)
	if isUnauthorizedError(err) {
		log.Printf("[WARNING] user is unauthorized to retrieve the default span")
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defaultSpanPath := []string{}
	for _, spanObj := range spanList.Results {
		if *spanObj.IsDefault {
			defaultSpanPath = append(defaultSpanPath, *spanObj.Path)
		}
	}
	if len(defaultSpanPath) == 0 {
		return "", fmt.Errorf("no default span path found")
	}
	return defaultSpanPath[0], nil
}

func patchVpcSecurityProfile(d *schema.ResourceData, connector client.Connector, projectID string) error {
	enabled := false
	defaultSecurityProfile := d.Get("default_security_profile")
	if defaultSecurityProfile != nil {
		dsp := defaultSecurityProfile.([]interface{})
		if len(dsp) > 0 {
			northSouthFirewall := dsp[0].(map[string]interface{})["north_south_firewall"]
			if northSouthFirewall != nil {
				nsfw := northSouthFirewall.([]interface{})
				if len(nsfw) > 0 {
					elem := nsfw[0].(map[string]interface{})
					enabled = elem["enabled"].(bool)
				}
			}
		}
	}

	// For VPC security profile, we use Multitenancy client type
	sessionContext := utl.SessionContext{ClientType: utl.Multitenancy}
	client := cliVpcSecurityProfilesClient(sessionContext, connector)
	if client == nil {
		return fmt.Errorf("unsupported client type")
	}
	objSec, err := client.Get(utl.DefaultOrgID, projectID, "default")
	if isNotFoundError(err) {
		return fmt.Errorf("failed to fetch the details of the VPC security profile: %v", err)
	}
	// Default security profile is created by NSX, we can assume that it's there already
	obj := model.VpcSecurityProfile{
		DisplayName: objSec.DisplayName,
		Description: objSec.Description,
		NorthSouthFirewall: &model.NorthSouthFirewall{
			Enabled: &enabled,
		},
	}
	return client.Patch(utl.DefaultOrgID, projectID, "default", obj)
}

func setVpcSecurityProfileInSchema(d *schema.ResourceData, connector client.Connector, projectID string) error {
	// For VPC security profile, we use Multitenancy client type
	sessionContext := utl.SessionContext{ClientType: utl.Multitenancy}
	client := cliVpcSecurityProfilesClient(sessionContext, connector)
	if client == nil {
		return fmt.Errorf("unsupported client type")
	}
	obj, err := client.Get(utl.DefaultOrgID, projectID, "default")
	if isNotFoundError(err) {
		return nil
	}
	if err != nil {
		return err
	}

	enabled := false
	if obj.NorthSouthFirewall != nil && obj.NorthSouthFirewall.Enabled != nil {
		enabled = *obj.NorthSouthFirewall.Enabled
	}

	nsfw := map[string]interface{}{"enabled": &enabled}
	nsfws := []interface{}{nsfw}
	dsp := map[string]interface{}{"north_south_firewall": nsfws}
	dsps := []interface{}{dsp}

	d.Set("default_security_profile", dsps)
	return nil
}

func resourceNsxtPolicyProjectCreate(d *schema.ResourceData, m interface{}) error {

	// Initialize resource Id and verify this ID is not yet used
	id, err := getOrGenerateID(d, m, resourceNsxtPolicyProjectExists)
	if err != nil {
		return err
	}

	connector := getPolicyConnector(m)
	err = resourceNsxtPolicyProjectPatch(connector, d, m, id)
	if err != nil {
		return handleCreateError("Project", id, err)
	}

	d.SetId(id)
	d.Set("nsx_id", id)

	return resourceNsxtPolicyProjectRead(d, m)
}

func resourceNsxtPolicyProjectRead(d *schema.ResourceData, m interface{}) error {
	connector := getPolicyConnector(m)

	id := d.Id()
	if id == "" {
		return fmt.Errorf("error obtaining Project ID")
	}

	var obj model.Project
	sessionContext := projectSessionContext(d, m)
	client := cliProjectsClient(sessionContext, connector)
	if client == nil {
		return fmt.Errorf("unsupported client type")
	}
	var err error
	obj, err = client.Get(utl.DefaultOrgID, id, nil)
	if err != nil {
		return handleReadError(d, "Project", id, err)
	}

	d.Set("display_name", obj.DisplayName)
	d.Set("description", obj.Description)
	setPolicyTagsInSchema(d, obj.Tags)
	d.Set("nsx_id", id)
	d.Set("path", obj.Path)
	d.Set("revision", obj.Revision)
	if isPolicyGlobalManager(m) {
		if err := d.Set("policy_span_path", obj.PolicySpanPath); err != nil {
			return err
		}
	}

	d.Set("short_id", obj.ShortId)
	var siteInfosList []map[string]interface{}
	for _, item := range obj.SiteInfos {
		data := make(map[string]interface{})
		data["edge_cluster_paths"] = item.EdgeClusterPaths
		data["site_path"] = item.SitePath
		siteInfosList = append(siteInfosList, data)
	}
	d.Set("site_info", siteInfosList)
	d.Set("tier0_gateway_paths", obj.Tier0s)

	if !isPolicyGlobalManager(m) {
		if err = setVpcSecurityProfileInSchema(d, connector, id); err != nil {
			return err
		}
	}
	d.Set("activate_default_dfw_rules", obj.ActivateDefaultDfwRules)
	d.Set("external_ipv4_blocks", obj.ExternalIpv4Blocks)
	d.Set("tgw_external_connections", obj.TgwExternalConnections)
	d.Set("vc_folder", obj.VcFolder)
	d.Set("quotas", obj.Limits)

	if obj.Ipv6Blocks != nil {
		d.Set("ipv6_blocks", obj.Ipv6Blocks)
	}

	if util.NsxVersionHigherOrEqual("9.1.0") {
		// Set id_suffix if available
		d.Set("id_suffix", obj.IdSuffix)

		if obj.VpcDeploymentScope != nil {
			var nonDefaultSpanPaths []interface{}
			var defaultSpanRefs *string
			for _, spanRef := range obj.VpcDeploymentScope.SpanReferences {
				if spanRef.SpanPath == nil {
					continue
				}
				if spanRef.IsDefault != nil && *spanRef.IsDefault {
					defaultSpanRefs = spanRef.SpanPath
				} else {
					nonDefaultSpanPaths = append(nonDefaultSpanPaths, *spanRef.SpanPath)
				}
			}
			d.Set("default_span_path", defaultSpanRefs)
			d.Set("non_default_span_paths", nonDefaultSpanPaths)
			d.Set("zone_external_ids", stringList2Interface(obj.VpcDeploymentScope.ZoneExternalIds))
		}
	}
	return nil
}

func resourceNsxtPolicyProjectUpdate(d *schema.ResourceData, m interface{}) error {

	id := d.Id()
	if id == "" {
		return fmt.Errorf("error obtaining Project ID")
	}

	connector := getPolicyConnector(m)
	err := resourceNsxtPolicyProjectPatch(connector, d, m, id)
	if err != nil {
		return handleUpdateError("Project", id, err)
	}

	return resourceNsxtPolicyProjectRead(d, m)
}

func resourceNsxtPolicyProjectDelete(d *schema.ResourceData, m interface{}) error {
	id := d.Id()
	if id == "" {
		return fmt.Errorf("error obtaining Project ID")
	}

	connector := getPolicyConnector(m)
	sessionContext := projectSessionContext(d, m)
	client := cliProjectsClient(sessionContext, connector)
	if client == nil {
		return fmt.Errorf("unsupported client type")
	}
	err := client.Delete(utl.DefaultOrgID, id, nil)

	if err != nil {
		return handleDeleteError("Project", id, err)
	}

	return nil
}
