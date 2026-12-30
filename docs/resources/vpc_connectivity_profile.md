---
subcategory: "VPC"
page_title: "NSXT: nsxt_vpc_connectivity_profile"
description: A resource to configure Connectivity Profile for VPC.
---

# nsxt_vpc_connectivity_profile

This resource manages a VPC connectivity profile in an NSX project.

NSX Policy Manager supports this resource starting with NSX 9.0. Global Manager
supports it starting with NSX 9.2 when FNS multitenancy is enabled.

## Example Usage

```hcl
resource "nsxt_vpc_connectivity_profile" "test" {
  context {
    project_id = "dev"
  }

  display_name = "test"
  description  = "Terraform provisioned profile"

  transit_gateway_path = nsxt_policy_transit_gateway.gw1.path
  service_gateway {
    nat_config {
      enable_default_snat = true
    }
    enable = true
  }
}
```

## Global Manager Example

Use a provider configured for Global Manager. Set the project context for both
the profile and the transit gateway lookup to the same Global Manager project.
This example assumes an existing project with ID `dev` and an existing transit
gateway named `tgw1` in that project.

```hcl
data "nsxt_policy_transit_gateway" "gm" {
  context {
    project_id = "dev"
  }
  display_name = "tgw1"
}

resource "nsxt_vpc_connectivity_profile" "gm" {
  context {
    project_id = "dev"
  }

  display_name         = "profile1"
  transit_gateway_path = data.nsxt_policy_transit_gateway.gm.path
}
```

## Argument Reference

The following arguments are supported:

* `display_name` - (Required) Display name of the resource.
* `description` - (Optional) Description of the resource.
* `tag` - (Optional) A list of scope + tag pairs to associate with this resource.
* `nsx_id` - (Optional) The NSX ID of this resource. If set, this ID will be used to create the resource.
* `context` - (Required) Project context for the profile.
    * `project_id` - (Required) ID of the project that owns the profile.
* `transit_gateway_path` - (Required) Transit Gateway path.
* `private_tgw_ip_blocks` - (Optional) Policy path of Private IP block
* `external_ip_blocks` - (Optional) Policy path of External IP block
* `ipv6_blocks` - (Optional) List of policy paths of external IPv6 blocks. These blocks must be a subset of the Project's ipv6_blocks. Only IP address blocks with EXTERNAL visibility and ip_address_type IPV6 are supported. Maximum 5 entries.
* `service_gateway` - (Optional) Service Gateway configuration
    * `nat_config` - (Optional) NAT configuration
        * `enable_default_snat` - (Optional) Auto configured SNAT for private subnet.
        * `auto_snat_ip_block` - (Optional) Policy path of the IP block used to share with VPC user for configuring default SNAT.
    * `qos_config` - (Optional) None
        * `ingress_qos_profile_path` - (Optional) Policy path to gateway QoS profile in ingress direction.
        * `egress_qos_profile_path` - (Optional) Policy path to gateway QoS profile in egress direction.
    * `enable` - (Optional) Status of the VPC attachment SR.
    * `edge_cluster_paths` - (Optional) Array of edge cluster or service cluster path for VPC service instance realization. Edge / Service cluster must be associated with the Project. Edge cluster path shall be specified when VPC is connected to centralised transit gateway and service cluster path shall be specified when VPC is connected to distributed transit gateway Changing edge or service cluster is allowed but relocation of vpc services to new cluster is a disruptive operation and affects traffic.

## Attributes Reference

In addition to arguments listed above, the following attributes are exported:

* `id` - ID of the resource.
* `revision` - Indicates current revision number of the object as seen by NSX-T API server. This attribute can be useful for debugging.
* `path` - The NSX path of the policy resource.

## Importing

An existing object can be [imported][docs-import] into this resource, via the following command:

[docs-import]: https://developer.hashicorp.com/terraform/cli/import

```shell
terraform import nsxt_vpc_connectivity_profile.test PATH
```

Use the profile's NSX policy path as the import ID. For a profile managed through
Global Manager, use the Global Manager provider configuration and the
project-scoped policy path.

```shell
terraform import nsxt_vpc_connectivity_profile.gm /orgs/default/projects/dev/vpc-connectivity-profiles/profile-id
```
