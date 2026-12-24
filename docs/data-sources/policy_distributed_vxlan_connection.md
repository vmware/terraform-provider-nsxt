---
subcategory: "EVPN"
page_title: "NSXT: policy_distributed_vxlan_connection"
description: Policy distributed VXLAN connection data source.
---

# nsxt_policy_distributed_vxlan_connection

This data source provides information about Distributed VXLAN Connection on NSX.

This data source is applicable to NSX Policy Manager.

On Global Manager 9.2 or later, set `discovered_site_id` to read a site-owned object through `/discovered-sites`. Omit it to read a GM-owned connection under `/global-infra`.

## Example Usage

```hcl
data "nsxt_policy_distributed_vxlan_connection" "test" {
  display_name = "test"
}
```

## Argument Reference

* `discovered_site_id` - (Optional) Registered site ID for a read-only lookup. Requires Global Manager 9.2 or later.
* `id` - (Optional) The ID of distributed VXLAN connection to retrieve.
* `display_name` - (Optional) The Display Name prefix of the distributed VXLAN connection to retrieve.

## Attributes Reference

In addition to arguments listed above, the following attributes are exported:

* `description` - The description of the resource.
* `path` - The NSX path of the policy resource.
