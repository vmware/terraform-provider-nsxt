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
	dnssvcs "github.com/vmware/terraform-provider-nsxt/api/orgs/projects/dns_services"
	"github.com/vmware/vsphere-automation-sdk-go/runtime/protocol/client"
	"github.com/vmware/vsphere-automation-sdk-go/services/nsxt/model"

	utl "github.com/vmware/terraform-provider-nsxt/api/utl"
	"github.com/vmware/terraform-provider-nsxt/nsxt/util"
)

var cliDnsZonesClient = dnssvcs.NewZonesClient

var policyDnsZonePathExample = "/orgs/[org]/projects/[project]/dns-services/[dns-service]"

func resourceNsxtPolicyDnsZone() *schema.Resource {
	return &schema.Resource{
		Create:        resourceNsxtPolicyDnsZoneCreate,
		Read:          resourceNsxtPolicyDnsZoneRead,
		Update:        resourceNsxtPolicyDnsZoneUpdate,
		Delete:        resourceNsxtPolicyDnsZoneDelete,
		CustomizeDiff: validateDnsZoneSoaDiff,
		Importer: &schema.ResourceImporter{
			State: nsxtParentPathResourceImporter,
		},
		Schema: map[string]*schema.Schema{
			"nsx_id":       getNsxIDSchema(),
			"path":         getPathSchema(),
			"display_name": getDisplayNameSchema(),
			"description":  getDescriptionSchema(),
			"revision":     getRevisionSchema(),
			"tag":          getTagsSchema(),
			"parent_path":  getPolicyPathSchema(true, true, "Policy path of the parent DnsService"),
			"dns_domain_name": {
				Type:        schema.TypeString,
				Required:    true,
				Description: "The domain name for this zone (e.g. 'example.com'). NSX allows renaming empty zones on supported builds.",
			},
			"resolution_scope": {
				Type:     schema.TypeSet,
				Optional: true,
				Elem: &schema.Schema{
					Type:         schema.TypeString,
					ValidateFunc: validatePolicyPath(),
				},
				Description: "Optional set of VPC policy paths for split-horizon DNS. When set, only workloads in the specified VPCs can resolve this zone. When empty, all VPCs in the project can resolve it.",
			},
			"ttl": {
				Type:         schema.TypeInt,
				Optional:     true,
				Default:      300,
				ValidateFunc: validation.IntBetween(30, 86400),
				Description:  "Default Time-To-Live in seconds for DNS records in this zone (30-86400).",
			},
			"soa": {
				Type:     schema.TypeList,
				Optional: true,
				Computed: true,
				MaxItems: 1,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"primary_nameserver": {
							Type:        schema.TypeString,
							Optional:    true,
							Computed:    true,
							Description: "FQDN of the primary nameserver (must not end with a trailing dot).",
						},
						"responsible_party": {
							Type:        schema.TypeString,
							Optional:    true,
							Computed:    true,
							Description: "Zone administrator email in DNS format (must not end with a trailing dot).",
						},
						"serial_number": {
							ValidateFunc: validateDnsSoaUint32,
							Type:         schema.TypeInt,
							Optional:     true,
							Computed:     true,
							Description:  "Zone serial number.",
						},
						"refresh_interval": {
							ValidateFunc: validateDnsSoaUint32,
							Type:         schema.TypeInt,
							Optional:     true,
							Computed:     true,
							Description:  "Interval in seconds for secondary nameservers to refresh zone data.",
						},
						"retry_interval": {
							ValidateFunc: validateDnsSoaUint32,
							Type:         schema.TypeInt,
							Optional:     true,
							Computed:     true,
							Description:  "Interval in seconds for secondary nameservers to retry a failed refresh.",
						},
						"expire_time": {
							ValidateFunc: validateDnsSoaUint32,
							Type:         schema.TypeInt,
							Optional:     true,
							Computed:     true,
							Description:  "Time in seconds after which secondary nameservers stop serving zone data.",
						},
						"negative_cache_ttl": {
							Type:         schema.TypeInt,
							Optional:     true,
							Computed:     true,
							ValidateFunc: validation.IntBetween(0, 86400),
							Description:  "TTL in seconds for NXDOMAIN responses (0-86400).",
						},
					},
				},
			},
		},
	}
}

func validateDnsSoaUint32(value interface{}, key string) ([]string, []error) {
	n, ok := value.(int)
	if !ok || n < 1 || int64(n) > 4294967295 {
		return nil, []error{fmt.Errorf("%s must be between 1 and 4294967295", key)}
	}
	return nil, nil
}

// Create and Update recheck SOA timer ordering once planned values are resolved.
func validateDnsZoneSoaDiff(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	if !d.HasChange("soa") {
		return nil
	}
	timer := func(name string) int64 {
		if n, ok := d.GetOk("soa.0." + name); ok {
			if seconds, ok := n.(int); ok {
				return int64(seconds)
			}
		}
		return 0
	}
	return validateDnsSoaTimers(timer("retry_interval"),
		timer("refresh_interval"), timer("expire_time"))
}

// validateDnsSoaTimers compares available timers. NSX supplies omitted values.
func validateDnsSoaTimers(retry, refresh, expire int64) error {
	if (retry > 0 && refresh > 0 && retry >= refresh) ||
		(refresh > 0 && expire > 0 && refresh >= expire) ||
		(retry > 0 && expire > 0 && retry >= expire) {
		return fmt.Errorf("soa timers must satisfy retry_interval < refresh_interval < expire_time")
	}
	return nil
}

func validateDnsZoneSoa(soa *model.DnsZoneSoa) error {
	timer := func(value *int64) int64 {
		if value != nil {
			return *value
		}
		return 0
	}
	return validateDnsSoaTimers(timer(soa.RetryInterval),
		timer(soa.RefreshInterval), timer(soa.ExpireTime))
}

func resourceNsxtPolicyDnsZoneExists(sessionContext utl.SessionContext, parentPath string, id string, connector client.Connector) (bool, error) {
	parents, pathErr := parseStandardPolicyPathVerifySize(parentPath, 3, policyDnsZonePathExample)
	if pathErr != nil {
		return false, pathErr
	}
	c := cliDnsZonesClient(sessionContext, connector)
	if c == nil {
		return false, fmt.Errorf("unsupported client type for DNS zone")
	}
	_, err := c.Get(parents[0], parents[1], parents[2], id)
	if err == nil {
		return true, nil
	}
	if isNotFoundError(err) {
		return false, nil
	}
	return false, logAPIError("Error retrieving resource", err)
}

func policyDnsZoneFromSchema(d *schema.ResourceData) model.DnsZone {
	displayName := d.Get("display_name").(string)
	description := d.Get("description").(string)
	tags := getPolicyTagsFromSchema(d)
	dnsDomain := d.Get("dns_domain_name").(string)
	ttl := int64(d.Get("ttl").(int))

	obj := model.DnsZone{
		DisplayName:   &displayName,
		Description:   &description,
		Tags:          tags,
		DnsDomainName: &dnsDomain,
		Ttl:           &ttl,
		// NSX requires the SOA object; an empty object requests server defaults.
		Soa: &model.DnsZoneSoa{},
	}

	obj.ResolutionScope = getStringListFromSchemaSet(d, "resolution_scope")

	soaList := d.Get("soa").([]interface{})
	if len(soaList) > 0 {
		soaMap := soaList[0].(map[string]interface{})
		soa := &model.DnsZoneSoa{}
		if v, ok := soaMap["primary_nameserver"].(string); ok && v != "" {
			soa.PrimaryNameserver = &v
		}
		if v, ok := soaMap["responsible_party"].(string); ok && v != "" {
			soa.ResponsibleParty = &v
		}
		if v, ok := soaMap["serial_number"].(int); ok && v > 0 {
			sn := int64(v)
			soa.SerialNumber = &sn
		}
		if v, ok := soaMap["refresh_interval"].(int); ok && v > 0 {
			ri := int64(v)
			soa.RefreshInterval = &ri
		}
		if v, ok := soaMap["retry_interval"].(int); ok && v > 0 {
			ri := int64(v)
			soa.RetryInterval = &ri
		}
		if v, ok := soaMap["expire_time"].(int); ok && v > 0 {
			et := int64(v)
			soa.ExpireTime = &et
		}
		if v, ok := soaMap["negative_cache_ttl"].(int); ok && v >= 0 {
			nc := int64(v)
			soa.NegativeCacheTtl = &nc
		}
		obj.Soa = soa
	}

	return obj
}

func policyDnsZoneToSchema(d *schema.ResourceData, obj model.DnsZone) {
	setPolicyTagsInSchema(d, obj.Tags)
	d.Set("display_name", obj.DisplayName)
	d.Set("description", obj.Description)
	d.Set("revision", obj.Revision)
	d.Set("path", obj.Path)
	d.Set("nsx_id", obj.Id)
	d.Set("dns_domain_name", obj.DnsDomainName)
	if obj.Ttl != nil {
		d.Set("ttl", int(*obj.Ttl))
	}
	d.Set("resolution_scope", obj.ResolutionScope)
	if obj.Soa != nil {
		soaMap := map[string]interface{}{}
		if obj.Soa.PrimaryNameserver != nil {
			soaMap["primary_nameserver"] = *obj.Soa.PrimaryNameserver
		}
		if obj.Soa.ResponsibleParty != nil {
			soaMap["responsible_party"] = *obj.Soa.ResponsibleParty
		}
		if obj.Soa.SerialNumber != nil {
			soaMap["serial_number"] = int(*obj.Soa.SerialNumber)
		}
		if obj.Soa.RefreshInterval != nil {
			soaMap["refresh_interval"] = int(*obj.Soa.RefreshInterval)
		}
		if obj.Soa.RetryInterval != nil {
			soaMap["retry_interval"] = int(*obj.Soa.RetryInterval)
		}
		if obj.Soa.ExpireTime != nil {
			soaMap["expire_time"] = int(*obj.Soa.ExpireTime)
		}
		if obj.Soa.NegativeCacheTtl != nil {
			soaMap["negative_cache_ttl"] = int(*obj.Soa.NegativeCacheTtl)
		}
		d.Set("soa", []interface{}{soaMap})
	}
}

func resourceNsxtPolicyDnsZoneCreate(d *schema.ResourceData, m interface{}) error {
	if !util.NsxVersionHigherOrEqual("9.2.0") {
		return fmt.Errorf("Policy DNS Zone resource requires NSX version 9.2.0 or higher")
	}
	connector := getPolicyConnector(m)
	parentPath := d.Get("parent_path").(string)
	sessionContext := getParentContext(d, m, parentPath)

	id, err := getOrGenerateIDWithParent(d, m, resourceNsxtPolicyDnsZoneExists)
	if err != nil {
		return err
	}

	org, project, dnsServiceID, pathErr := dnsServiceParentsFromPath(parentPath)
	if pathErr != nil {
		return pathErr
	}

	obj := policyDnsZoneFromSchema(d)
	if err := validateDnsZoneSoa(obj.Soa); err != nil {
		return err
	}
	log.Printf("[INFO] Creating DnsZone with ID %s under %s", id, parentPath)

	c := cliDnsZonesClient(sessionContext, connector)
	if c == nil {
		return fmt.Errorf("unsupported client type for DNS zone")
	}
	err = c.Patch(org, project, dnsServiceID, id, obj)
	if err != nil {
		return handleCreateError("DnsZone", id, err)
	}
	d.SetId(id)
	d.Set("nsx_id", id)
	return resourceNsxtPolicyDnsZoneRead(d, m)
}

func resourceNsxtPolicyDnsZoneRead(d *schema.ResourceData, m interface{}) error {
	connector := getPolicyConnector(m)

	id := d.Id()
	if id == "" {
		return fmt.Errorf("error obtaining DnsZone ID")
	}

	parentPath := d.Get("parent_path").(string)
	sessionContext := getParentContext(d, m, parentPath)
	org, project, dnsServiceID, pathErr := dnsServiceParentsFromPath(parentPath)
	if pathErr != nil {
		return pathErr
	}

	c := cliDnsZonesClient(sessionContext, connector)
	if c == nil {
		return fmt.Errorf("unsupported client type for DNS zone")
	}
	obj, err := c.Get(org, project, dnsServiceID, id)
	if err != nil {
		return handleReadError(d, "DnsZone", id, err)
	}
	policyDnsZoneToSchema(d, obj)
	return nil
}

func resourceNsxtPolicyDnsZoneUpdate(d *schema.ResourceData, m interface{}) error {
	connector := getPolicyConnector(m)

	id := d.Id()
	if id == "" {
		return fmt.Errorf("error obtaining DnsZone ID")
	}

	parentPath := d.Get("parent_path").(string)
	sessionContext := getParentContext(d, m, parentPath)
	org, project, dnsServiceID, pathErr := dnsServiceParentsFromPath(parentPath)
	if pathErr != nil {
		return pathErr
	}

	revision := int64(d.Get("revision").(int))
	obj := policyDnsZoneFromSchema(d)
	if err := validateDnsZoneSoa(obj.Soa); err != nil {
		return err
	}
	obj.Revision = &revision

	c := cliDnsZonesClient(sessionContext, connector)
	if c == nil {
		return fmt.Errorf("unsupported client type for DNS zone")
	}
	_, err := c.Update(org, project, dnsServiceID, id, obj)
	if err != nil {
		d.Partial(true)
		return handleUpdateError("DnsZone", id, err)
	}
	return resourceNsxtPolicyDnsZoneRead(d, m)
}

func resourceNsxtPolicyDnsZoneDelete(d *schema.ResourceData, m interface{}) error {
	connector := getPolicyConnector(m)

	id := d.Id()
	if id == "" {
		return fmt.Errorf("error obtaining DnsZone ID")
	}

	parentPath := d.Get("parent_path").(string)
	sessionContext := getParentContext(d, m, parentPath)
	org, project, dnsServiceID, pathErr := dnsServiceParentsFromPath(parentPath)
	if pathErr != nil {
		return pathErr
	}

	c := cliDnsZonesClient(sessionContext, connector)
	if c == nil {
		return fmt.Errorf("unsupported client type for DNS zone")
	}
	err := c.Delete(org, project, dnsServiceID, id)
	if err != nil {
		return handleDeleteError("DnsZone", id, err)
	}
	return nil
}
