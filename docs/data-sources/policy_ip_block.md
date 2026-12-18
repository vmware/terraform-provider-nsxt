---
subcategory: "IPAM"
page_title: "NSXT: policy_ip_block"
description: Policy IP Block data source.
---

# nsxt_policy_ip_block

This data source provides information about Policy IP Blocks configured on NSX.

This data source is applicable to NSX Policy Manager.

On Global Manager, omit `context` for global scope or set `context.project_id` for a project on NSX 9.2 or later.

## Example Usage

```hcl
data "nsxt_policy_ip_block" "test" {
  display_name = "ipblock1"
}
```

## Example Usage - Multi-Tenancy

```hcl
data "nsxt_policy_project" "demoproj" {
  display_name = "demoproj"
}

data "nsxt_policy_ip_block" "demoblock" {
  context {
    project_id = data.nsxt_policy_project.demoproj.id
  }
  display_name = "demoblock"
}
```

## Example Usage - Global Manager

With `global_manager = true`, use the discovered block path when configuring a Global Manager project.

```hcl
data "nsxt_policy_ip_block" "external" {
  discovered_site_id = "site-a"
  display_name       = "external"
}

resource "nsxt_policy_project" "example" {
  display_name         = "example"
  external_ipv4_blocks = [data.nsxt_policy_ip_block.external.path]
}
```

## Argument Reference

* `discovered_site_id` - (Optional) Read from the specified discovered site on Global Manager. Experimental, requires NSX 9.2.0 or later with FNS multitenancy enabled. Omit `context` when using this argument.
* `id` - (Optional) The ID of IP Block to retrieve.
* `display_name` - (Optional) The Display Name prefix of the IP Block to retrieve.
* `context` - (Optional) The context which the object belongs to
    * `project_id` - (Required) The ID of the project which the object belongs to

## Attributes Reference

In addition to arguments listed above, the following attributes are exported:

* `description` - The description of the resource.
* `path` - The NSX path of the policy resource.
* `ip_address_type` - IP address type reported by NSX for the block: `IPV4` or `IPV6`. Present when the API returns it (for example on NSX 9.2.0 and later for IPv6-capable deployments).
