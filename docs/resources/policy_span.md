---
subcategory: "Beta"
page_title: "NSXT: nsxt_policy_span"
description: Manage a federation PolicySpan.
---

# nsxt_policy_span

This resource manages a user-owned PolicySpan, which groups registered federation sites. Use an NSX 9.2 or later federation endpoint with `global_manager = true` in the provider configuration.

Use the [PolicySpan data source](../data-sources/policy_span.md) to read system-owned spans.

## Example Usage

```hcl
resource "nsxt_policy_span" "tenant" {
  display_name = "tenant-sites"
  sites = [
    "/global-infra/sites/site-east",
    "/global-infra/sites/site-west",
  ]
}
```

## Argument Reference

* `display_name` - (Required) Display name of the policy span.
* `sites` - (Required) Non-empty set of registered site paths in the form `/global-infra/sites/{site-id}`. NSX may reject removing a site if a dependent object still uses it.
* `description` - (Optional) Description of the policy span.
* `nsx_id` - (Optional) NSX ID to use when creating the policy span. Changing it replaces the resource.
* `tag` - (Optional) Set of scope and tag pairs to associate with the policy span.

## Attributes Reference

* `id` - ID of the policy span.
* `nsx_id` - NSX ID of the policy span.
* `path` - Canonical policy path in the form `/global-infra/policy-spans/{id}`.
* `revision` - Current revision of the policy span.

## Importing

Import a user-owned PolicySpan by its full policy path.

```shell
terraform import nsxt_policy_span.tenant /global-infra/policy-spans/tenant-sites
```
