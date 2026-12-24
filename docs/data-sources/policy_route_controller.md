---
subcategory: "Gateways and Routing"
page_title: "NSXT: policy_route_controller"
description: Policy route controller data source.
---

# nsxt_policy_route_controller

This data source provides information about a Route Controller on NSX.

This data source is applicable to NSX Policy Manager.

On Global Manager 9.2 or later, set `discovered_site_id` to read a site-owned object through `/discovered-sites`.

## Example Usage

```hcl
data "nsxt_policy_route_controller" "test" {
  display_name = "test"
}
```

## Argument Reference

* `discovered_site_id` - (Optional) Registered site ID for a read-only lookup. Requires Global Manager 9.2 or later.
* `id` - (Optional) The ID of route controller to retrieve.
* `display_name` - (Optional) The Display Name prefix of the route controller to retrieve.

## Attributes Reference

In addition to arguments listed above, the following attributes are exported:

* `description` - The description of the resource.
* `path` - The NSX path of the policy resource.
