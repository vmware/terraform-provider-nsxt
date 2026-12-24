---
subcategory: "Multitenancy"
page_title: "NSXT: nsxt_policy_ip_block_quota"
description: Look up an IP block quota by ID or display name.
---

# nsxt_policy_ip_block_quota

Looks up an IP block quota through the NSX `limits` API. On Global Manager, omit both scope arguments to look up a global quota.

## Example Usage

```hcl
data "nsxt_policy_ip_block_quota" "project" {
  context {
    project_id = "project-a"
  }
  display_name = "small-quota"
}

data "nsxt_policy_ip_block_quota" "site" {
  discovered_site_id = "site-a"
  id                 = "small-quota"
}
```

## Argument Reference

* `id` - (Optional) ID of the quota.
* `display_name` - (Optional) Display name prefix identifying a single quota.
* `context` - (Optional) Look up a project quota. Project lookups on Global Manager require NSX 9.2 or later.
    * `project_id` - (Required) ID of the project.
* `discovered_site_id` - (Optional) Read a discovered site's quota on Global Manager 9.2 or later with FNS multitenancy enabled. Omit `context` when using this argument.

## Attributes Reference

* `description` - Description of the quota.
* `path` - NSX policy path of the quota.
