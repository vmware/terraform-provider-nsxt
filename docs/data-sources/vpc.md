---
subcategory: "VPC"
page_title: "NSXT: vpc"
description: VPC data source.
---

# nsxt_vpc

This data source provides information about VPC configured on NSX.
This data source is applicable to NSX Policy Manager and is supported with NSX 9.0.0 onwards.

Global Manager support is experimental and requires NSX 9.2.0 or later with FNS multitenancy enabled. Set `global_manager = true` on the provider. Specify the Global Manager project ID in the `context` block.

## Example Usage

```hcl
data "nsxt_policy_project" "demoproj" {
  display_name = "demoproj"
}

data "nsxt_vpc" "test" {
  context {
    project_id = data.nsxt_policy_project.demoproj.id
  }
  display_name = "vpc1"
}
```

## Argument Reference

* `id` - (Optional) The ID of VPC to retrieve. If ID is specified, no additional argument should be configured.
* `display_name` - (Optional) The Display Name prefix of the VPC to retrieve.
* `context` - (Required) The context which the object belongs to
    * `project_id` - (Required) The ID of the project which the object belongs to

## Attributes Reference

In addition to arguments listed above, the following attributes are exported:

* `description` - The description of the resource.
* `path` - The NSX path of the policy resource.
* `short_id` - Defaults to id if id is less than equal to 8 characters or defaults to random generated id if not set.
