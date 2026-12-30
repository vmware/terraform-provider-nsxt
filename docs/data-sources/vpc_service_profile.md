---
subcategory: "VPC"
page_title: "NSXT: vpc_service_profile"
description: VPC Service Profile data source.
---

# nsxt_vpc_service_profile

This data source looks up a VPC service profile within an NSX project.

NSX Policy Manager supports this data source starting with NSX 9.0. Global
Manager supports it starting with NSX 9.2 when FNS multitenancy is enabled.

## Example Usage

```hcl
data "nsxt_policy_project" "demoproj" {
  display_name = "demoproj"
}

data "nsxt_vpc_service_profile" "test" {
  context {
    project_id = data.nsxt_policy_project.demoproj.id
  }
  display_name = "profile1"
}
```

## Global Manager Example

Configure the NSX provider with `global_manager = true` and set
`context.project_id` to the ID of the project that owns the profile.
This example looks up the `dev-services` profile by its NSX ID.

```hcl
data "nsxt_vpc_service_profile" "gm" {
  context {
    project_id = "dev"
  }

  id = "dev-services"
}
```

## Look Up the Default VPC Service Profile

```hcl
data "nsxt_vpc_service_profile" "test" {
  context {
    project_id = "default"
  }
  is_default = true
}

output "nsxt_vpc_service_profile_test" {
  value = data.nsxt_vpc_service_profile.test.display_name
}
```

## Argument Reference

Set exactly one of `id`, `display_name`, or `is_default`.

* `id` - (Optional) NSX ID of the service profile.
* `display_name` - (Optional) Display name or name prefix. Global Manager lookups prefer an exact match across all pages. If there is no exact match, the prefix must identify a single profile.
* `is_default` - (Optional) Use `true` for the default profile or `false` for a non-default profile. On Global Manager, the filter must match exactly one profile in the project.
* `context` - (Required) Project context for the lookup.
    * `project_id` - (Required) ID of the project that owns the profile.

## Attributes Reference

In addition to arguments listed above, the following attributes are exported:

* `description` - The description of the resource.
* `path` - The NSX path of the policy resource.
* `is_default` - Specifies if the VPC Service Profile is set as the default.
