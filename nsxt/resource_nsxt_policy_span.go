// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package nsxt

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/vmware/vsphere-automation-sdk-go/runtime/protocol/client"
	"github.com/vmware/vsphere-automation-sdk-go/services/nsxt-gm/global_infra"
	"github.com/vmware/vsphere-automation-sdk-go/services/nsxt-gm/model"

	"github.com/vmware/terraform-provider-nsxt/nsxt/util"
)

const policySpanResourceType = "PolicySpan"
const policySpanPathPrefix = "/global-infra/policy-spans/"
const policySpanMinVersion = "9.2.0"

var policySpanSitePath = regexp.MustCompile(`^/global-infra/sites/[^/\s?#]+$`)

func resourceNsxtPolicySpan() *schema.Resource {
	return &schema.Resource{
		Create: resourceNsxtPolicySpanCreate,
		Read:   resourceNsxtPolicySpanRead,
		Update: resourceNsxtPolicySpanUpdate,
		Delete: resourceNsxtPolicySpanDelete,
		Importer: &schema.ResourceImporter{
			State: resourceNsxtPolicySpanImport,
		},
		Schema: map[string]*schema.Schema{
			"nsx_id":       getNsxIDSchema(),
			"display_name": getDisplayNameSchema(),
			"description":  getDescriptionSchema(),
			"path":         getPathSchema(),
			"revision":     getRevisionSchema(),
			"tag":          getTagsSchema(),
			"sites": {
				Type:        schema.TypeSet,
				Required:    true,
				MinItems:    1,
				Description: "Policy paths of the registered sites in the span",
				Elem: &schema.Schema{
					Type: schema.TypeString,
					ValidateFunc: validation.StringMatch(policySpanSitePath,
						"must be a site path of the form /global-infra/sites/{site-id}"),
				},
			},
		},
	}
}

func getPolicySpanClient(m interface{}) (global_infra.PolicySpansClient, error) {
	clients, ok := m.(nsxtClients)
	if !ok || !clients.PolicyGlobalManager {
		return nil, globalManagerOnlyError()
	}

	connector := getPolicyConnector(clients)
	version := clients.PolicyVersion
	if version == "" {
		var err error
		version, err = getNSXVersion(connector)
		if err != nil {
			return nil, err
		}
	}
	if !util.VersionHigherOrEqual(version, policySpanMinVersion) {
		return nil, fmt.Errorf("PolicySpan requires NSX version %s or higher", policySpanMinVersion)
	}
	return global_infra.NewPolicySpansClient(connector), nil
}

func getPolicySpanFromSchema(d *schema.ResourceData) model.PolicySpan {
	displayName, _ := d.Get("display_name").(string)
	description, _ := d.Get("description").(string)
	return model.PolicySpan{
		DisplayName: &displayName,
		Description: &description,
		Sites:       getStringListFromSchemaSet(d, "sites"),
		Tags:        getGMTagsFromSchema(d),
	}
}

func setPolicySpanInSchema(d *schema.ResourceData, span model.PolicySpan) error {
	for key, value := range map[string]interface{}{
		"display_name": span.DisplayName,
		"description":  span.Description,
		"path":         span.Path,
		"revision":     span.Revision,
		"sites":        span.Sites,
	} {
		if err := d.Set(key, value); err != nil {
			return err
		}
	}
	setGMTagsInSchema(d, span.Tags)
	return nil
}

func getUserOwnedPolicySpan(spans global_infra.PolicySpansClient, id string) (model.PolicySpan, error) {
	if id == "" || !isValidID(id) {
		return model.PolicySpan{}, fmt.Errorf("invalid PolicySpan ID %q", id)
	}
	span, err := spans.Get(id)
	if err != nil {
		return span, err
	}
	if span.SystemOwned != nil && *span.SystemOwned {
		return span, fmt.Errorf("PolicySpan %q is system-owned and can only be used as a data source", id)
	}
	return span, nil
}

func resourceNsxtPolicySpanCreate(d *schema.ResourceData, m interface{}) error {
	spans, err := getPolicySpanClient(m)
	if err != nil {
		return err
	}
	id, err := getOrGenerateID(d, m, func(id string, _ client.Connector, _ bool) (bool, error) {
		_, err := spans.Get(id)
		if isNotFoundError(err) {
			return false, nil
		}
		if err != nil {
			return false, logAPIError(fmt.Sprintf("Failed to check whether PolicySpan %s exists", id), err)
		}
		return true, nil
	})
	if err != nil {
		return err
	}

	// PUT without a revision creates a span and cannot overwrite an existing span.
	span, err := spans.Update(id, getPolicySpanFromSchema(d))
	if err != nil {
		return handleCreateError(policySpanResourceType, id, err)
	}
	d.SetId(id)
	if err := d.Set("nsx_id", id); err != nil {
		return err
	}
	return setPolicySpanInSchema(d, span)
}

func resourceNsxtPolicySpanRead(d *schema.ResourceData, m interface{}) error {
	spans, err := getPolicySpanClient(m)
	if err != nil {
		return err
	}
	id := d.Id()
	span, err := getUserOwnedPolicySpan(spans, id)
	if err != nil {
		return handleReadError(d, policySpanResourceType, id, err)
	}
	if err := d.Set("nsx_id", id); err != nil {
		return err
	}
	return setPolicySpanInSchema(d, span)
}

func resourceNsxtPolicySpanUpdate(d *schema.ResourceData, m interface{}) error {
	spans, err := getPolicySpanClient(m)
	if err != nil {
		return err
	}
	id := d.Id()
	if _, err := getUserOwnedPolicySpan(spans, id); err != nil {
		return handleUpdateError(policySpanResourceType, id, err)
	}

	revision, _ := d.Get("revision").(int)
	revision64 := int64(revision)
	span := getPolicySpanFromSchema(d)
	span.Revision = &revision64
	span, err = spans.Update(id, span)
	if err != nil {
		return handleUpdateError(policySpanResourceType, id, err)
	}
	return setPolicySpanInSchema(d, span)
}

func resourceNsxtPolicySpanDelete(d *schema.ResourceData, m interface{}) error {
	spans, err := getPolicySpanClient(m)
	if err != nil {
		return err
	}
	id := d.Id()
	if _, err := getUserOwnedPolicySpan(spans, id); err != nil {
		return handleDeleteError(policySpanResourceType, id, err)
	}
	if err := spans.Delete(id); err != nil {
		return handleDeleteError(policySpanResourceType, id, err)
	}
	return nil
}

func resourceNsxtPolicySpanImport(d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	path := d.Id()
	id, ok := strings.CutPrefix(path, policySpanPathPrefix)
	if !ok || !isValidID(id) || strings.ContainsAny(id, "?#") || validateImportPolicyPath(path) != nil {
		return nil, fmt.Errorf("invalid PolicySpan import path %q, expected %s{id}", path, policySpanPathPrefix)
	}
	spans, err := getPolicySpanClient(m)
	if err != nil {
		return nil, err
	}
	if _, err := getUserOwnedPolicySpan(spans, id); err != nil {
		return nil, logAPIError(fmt.Sprintf("Failed to import PolicySpan %s", id), err)
	}
	d.SetId(id)
	return []*schema.ResourceData{d}, nil
}
