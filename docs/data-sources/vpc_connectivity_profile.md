---
subcategory: "VPC"
page_title: "NSXT: vpc_connectivity_profile"
description: VPC Connectivity Profile data source.
---

# nsxt_vpc_connectivity_profile

This data source looks up a VPC connectivity profile within an NSX project.

NSX Policy Manager supports this data source starting with NSX 9.0. Global
Manager supports it starting with NSX 9.2 when FNS multitenancy is enabled.

## Example Usage

```hcl
data "nsxt_policy_project" "demoproj" {
  display_name = "demoproj"
}

data "nsxt_vpc_connectivity_profile" "test" {
  context {
    project_id = data.nsxt_policy_project.demoproj.id
  }
  display_name = "profile1"
}
```

## Global Manager Example

Use a provider configured for Global Manager and set `context.project_id` to
the Global Manager project that owns the profile. A lookup by ID uses the
profile ID, as shown below. To look up the profile by name, use `display_name`
as in the preceding example.

```hcl
data "nsxt_vpc_connectivity_profile" "gm" {
  context {
    project_id = "dev"
  }
  id = "profile-id"
}
```

## Look Up the Default VPC Connectivity Profile

```hcl
data "nsxt_vpc_connectivity_profile" "test" {
  context {
    project_id = "default"
  }
  is_default = true
}

output "nsxt_vpc_connectivity_profile_test" {
  value = data.nsxt_vpc_connectivity_profile.test.display_name
}
```

## Argument Reference

Set exactly one of `id`, `display_name`, or `is_default`.

* `id` - (Optional) ID of the connectivity profile to retrieve.
* `display_name` - (Optional) Display name or name prefix of the profile. On Global Manager, an exact match takes precedence over a prefix match. If only prefixes match, the prefix must identify a single profile.
* `is_default` - (Optional) Use `true` to look up the default profile or `false` to look up a non-default profile. On Global Manager, the filter must identify a single profile.
* `context` - (Required) Project context for the lookup.
    * `project_id` - (Required) ID of the project that owns the profile.

## Attributes Reference

In addition to arguments listed above, the following attributes are exported:

* `description` - The description of the resource.
* `path` - The NSX path of the policy resource.
* `is_default` - Specifies if the VPC Connectivity Profile is set as the default.
