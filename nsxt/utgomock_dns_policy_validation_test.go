// SPDX-License-Identifier: MPL-2.0

package nsxt

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

func TestUnitNsxt_DnsPolicyValidation(t *testing.T) {
	// The legacy SDK uses this sentinel for values unavailable during planning.
	const unknown = "74D93920-ED26-11E3-AC10-0800200C9A66"
	parent := "/orgs/default/projects/default/dns-services/dns"
	for _, tc := range []struct {
		name     string
		resource *schema.Resource
		config   map[string]interface{}
		want     string
	}{
		{"soa bounds", resourceNsxtPolicyDnsZone(), map[string]interface{}{
			"parent_path": parent, "dns_domain_name": "example.com",
			"soa": []interface{}{map[string]interface{}{"serial_number": 0}},
		}, "serial_number must be between"},
		{"soa ordering", resourceNsxtPolicyDnsZone(), map[string]interface{}{
			"parent_path": parent, "dns_domain_name": "example.com",
			"soa": []interface{}{map[string]interface{}{
				"retry_interval": 3600, "refresh_interval": 3600, "expire_time": 604800,
			}},
		}, "soa timers must satisfy"},
		{"valid soa at maximum", resourceNsxtPolicyDnsZone(), map[string]interface{}{
			"parent_path": parent, "dns_domain_name": "example.com",
			"soa": []interface{}{map[string]interface{}{
				"serial_number": float64(4294967295), "retry_interval": 1,
				"refresh_interval": 3600, "expire_time": float64(4294967295),
			}},
		}, ""},
		{"omitted soa timers", resourceNsxtPolicyDnsZone(), map[string]interface{}{
			"parent_path": parent, "dns_domain_name": "example.com",
			"soa": []interface{}{map[string]interface{}{"retry_interval": 3600}},
		}, ""},
		{"unknown soa timer", resourceNsxtPolicyDnsZone(), map[string]interface{}{
			"parent_path": parent, "dns_domain_name": "example.com",
			"soa": []interface{}{map[string]interface{}{
				"retry_interval": 3600, "refresh_interval": unknown, "expire_time": 604800,
			}},
		}, ""},
		{"membership upstream", resourceNsxtPolicyDnsRule(), map[string]interface{}{
			"parent_path": parent, "domain_patterns": []interface{}{"*.example.com"},
			"action_type": "UPDATE_MEMBERSHIP", "upstream_servers": []interface{}{"192.0.2.53"},
		}, "upstream_servers is not allowed"},
		{"non-unicast upstream", resourceNsxtPolicyDnsRule(), map[string]interface{}{
			"parent_path": parent, "domain_patterns": []interface{}{"*.example.com"},
			"action_type": "FORWARD", "upstream_servers": []interface{}{"127.0.0.1"},
		}, "must be an IPv4 or IPv6 unicast address"},
		{"IPv6 unicast upstream", resourceNsxtPolicyDnsRule(), map[string]interface{}{
			"parent_path": parent, "domain_patterns": []interface{}{"*.example.com"},
			"action_type": "FORWARD", "upstream_servers": []interface{}{"2001:db8::53"},
		}, ""},
		{"unknown upstream list", resourceNsxtPolicyDnsRule(), map[string]interface{}{
			"parent_path": parent, "domain_patterns": []interface{}{"*.example.com"},
			"action_type": "UPDATE_MEMBERSHIP", "upstream_servers": unknown,
		}, ""},
		{"TXT byte limit", resourceNsxtPolicyDnsRecord(), map[string]interface{}{
			"zone_path": parent + "/zones/zone", "record_type": "TXT",
			"record_name": "record", "record_values": []interface{}{strings.Repeat("é", 128)},
		}, "1 to 255 UTF-8 bytes"},
		{"empty TXT", resourceNsxtPolicyDnsRecord(), map[string]interface{}{
			"zone_path": parent + "/zones/zone", "record_type": "TXT",
			"record_name": "record", "record_values": []interface{}{""},
		}, "1 to 255 UTF-8 bytes"},
		{"valid TXT", resourceNsxtPolicyDnsRecord(), map[string]interface{}{
			"zone_path": parent + "/zones/zone", "record_type": "TXT",
			"record_name": "record", "record_values": []interface{}{"Valid TXT."},
		}, ""},
		{"unknown TXT value", resourceNsxtPolicyDnsRecord(), map[string]interface{}{
			"zone_path": parent + "/zones/zone", "record_type": "TXT",
			"record_name": "record", "record_values": []interface{}{"Known TXT.", unknown},
		}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.config["display_name"] = "dns-validation"
			if _, needsContext := tc.resource.Schema["context"]; needsContext {
				tc.config["context"] = []interface{}{map[string]interface{}{"project_id": "default"}}
			}
			config := terraform.NewResourceConfigRaw(tc.config)
			var messages []string
			for _, diagnostic := range tc.resource.Validate(config) {
				messages = append(messages, diagnostic.Summary+" "+diagnostic.Detail)
			}
			if len(messages) == 0 {
				if _, err := tc.resource.Diff(context.Background(), nil, config, nil); err != nil {
					messages = append(messages, err.Error())
				}
			}
			got := strings.Join(messages, "\n")
			if (tc.want == "" && got != "") || !strings.Contains(got, tc.want) {
				t.Fatalf("expected diagnostic %q, got %q", tc.want, got)
			}
		})
	}
}
