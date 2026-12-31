---
subcategory: "Beta"
page_title: "NSXT: policy_span"
description: Read a federation PolicySpan.
---

# nsxt_policy_span

This data source reads a user-owned or system-owned PolicySpan. Use an NSX 9.2 or later federation endpoint with `global_manager = true` in the provider configuration.

## Example Usage

```hcl
data "nsxt_policy_span" "site" {
  id = var.site_policy_span_id
}

output "site_paths" {
  value = data.nsxt_policy_span.site.sites
}
```

## Argument Reference

Specify exactly one lookup argument.

* `id` - (Optional) ID of the policy span.
* `display_name` - (Optional) Display name of the policy span. An exact match takes precedence. If there is no exact match, the prefix must match exactly one policy span.

## Attributes Reference

* `id` - ID of the policy span.
* `display_name` - Display name of the policy span.
* `description` - Description of the policy span.
* `path` - Canonical policy path in the form `/global-infra/policy-spans/{id}`.
* `revision` - Current revision of the policy span.
* `sites` - Set of site policy paths in the policy span.
* `tag` - Set of scope and tag pairs associated with the policy span.
