---
subcategory: "VPC"
page_title: "NSXT: policy_gateway_connection"
description: Policy gateway connection data source.
---

# nsxt_policy_gateway_connection

This data source provides information about Gateway Connection on NSX.

This data source is applicable to NSX Policy Manager and is supported with NSX 9.0.0 onwards.

On Global Manager 9.2 or later, omit `discovered_site_id` to look up a GM-owned connection under `/global-infra`.
Set it to read a connection owned by a local site.

## Example Usage

```hcl
data "nsxt_policy_gateway_connection" "test" {
  display_name = "test"
  tier0_path   = data.nsxt_policy_tier0_gateway.test.path
}
```

## Argument Reference

* `discovered_site_id` - (Optional) Read from the specified discovered site on Global Manager. Experimental, requires NSX 9.2.0 or later with FNS multitenancy enabled.
* `id` - (Optional) The ID of gateway connection to retrieve.
* `display_name` - (Optional) The Display Name prefix of the gateway connection to retrieve.
* `tier0_path` - (Optional) Path of Tier0 for this connection

## Attributes Reference

In addition to arguments listed above, the following attributes are exported:

* `description` - The description of the resource.
* `path` - The NSX path of the policy resource.
