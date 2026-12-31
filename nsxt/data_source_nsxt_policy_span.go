// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package nsxt

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/vmware/vsphere-automation-sdk-go/services/nsxt-gm/model"
)

func dataSourceNsxtPolicySpan() *schema.Resource {
	id := getDataSourceIDSchema()
	name := getDataSourceDisplayNameSchema()
	id.ExactlyOneOf = []string{"id", "display_name"}
	name.ExactlyOneOf = id.ExactlyOneOf

	tags := getTagsSchema()
	tags.Optional = false
	tags.Computed = true

	return &schema.Resource{
		Read: dataSourceNsxtPolicySpanRead,
		Schema: map[string]*schema.Schema{
			"id":           id,
			"display_name": name,
			"description":  getComputedDescriptionSchema(),
			"path":         getPathSchema(),
			"revision":     getRevisionSchema(),
			"tag":          tags,
			"sites": {
				Type:        schema.TypeSet,
				Computed:    true,
				Description: "Policy paths of the registered sites in the span",
				Elem:        &schema.Schema{Type: schema.TypeString},
			},
		},
	}
}

func dataSourceNsxtPolicySpanRead(d *schema.ResourceData, m interface{}) error {
	spans, err := getPolicySpanClient(m)
	if err != nil {
		return err
	}

	if id := d.Get("id").(string); !isValidID(id) {
		return fmt.Errorf("invalid PolicySpan ID %q", id)
	}
	span, err := lookupPolicyObject(d, policySpanResourceType, spans.Get,
		func(cursor *string) ([]model.PolicySpan, *string, error) {
			page, err := spans.List(cursor, nil, nil, nil, nil, nil, nil)
			return page.Results, page.Cursor, err
		}, func(item model.PolicySpan) *string { return item.DisplayName })
	if err != nil {
		return err
	}
	if span.Id == nil || *span.Id == "" {
		return fmt.Errorf("PolicySpan response is missing an ID")
	}
	if err := setPolicySpanInSchema(d, span); err != nil {
		return err
	}
	d.SetId(*span.Id)
	return nil
}
