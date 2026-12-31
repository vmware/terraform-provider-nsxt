// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package nsxt

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	utl "github.com/vmware/terraform-provider-nsxt/api/utl"
	"github.com/vmware/terraform-provider-nsxt/nsxt/util"
	"github.com/vmware/vsphere-automation-sdk-go/runtime/protocol/client"
)

// GM and Policy share the wire models for these operations. Restrict the
// REST adapter to the collection and item routes in the GM 9.2 spec.
var gmProjectRoute = regexp.MustCompile(`^/policy/api/v1/orgs/[^/]+/projects(/[^/]+(/(vpcs|vpc-service-profiles|vpc-connectivity-profiles|transit-gateways|centralized-network-attachments|infra/(ip-blocks|limits))(/[^/]+)?)?)?$`)

// Subnet deletion also lists the subnet's ports before issuing DELETE.
var gmVpcSubnetRoute = regexp.MustCompile(`^/policy/api/v1/orgs/[^/]+/projects/[^/]+/vpcs/[^/]+/subnets(/[^/]+(/ports)?)?$`)

var gmProjectShareRoute = regexp.MustCompile(`^/policy/api/v1/orgs/[^/]+/projects/[^/]+/infra/shares(/|$)`)

func (c nsxtClients) routeGMProjectRequest(req *http.Request) error {
	if gmProjectShareRoute.MatchString(req.URL.EscapedPath()) {
		return fmt.Errorf("Global Manager supports shares only under /global-infra")
	}
	path := req.URL.EscapedPath()
	if !gmProjectRoute.MatchString(path) && !gmVpcSubnetRoute.MatchString(path) {
		return nil
	}
	if !c.supportsFNS() {
		return fmt.Errorf("Global Manager project APIs require NSX 9.2.0 or later")
	}
	return setGMRESTPath(req.URL, "")
}

// Prefer the version of this provider alias when GM and LM versions differ.
func (c nsxtClients) supportsFNS() bool {
	version := c.PolicyVersion
	if version == "" {
		version = util.NsxVersion
	}
	return util.VersionHigherOrEqual(version, "9.2.0")
}

// Preserve SDK escaping, query parameters and the configured host.
func setGMRESTPath(u *url.URL, prefix string) error {
	path := "/global-manager/api/v1" + prefix + strings.TrimPrefix(u.EscapedPath(), "/policy/api/v1")
	decoded, err := url.PathUnescape(path)
	if err != nil {
		return err
	}
	u.Path, u.RawPath = decoded, path
	return nil
}

// Select the existing wire binding. The connector selects the GM endpoint.
func projectSessionContext(d *schema.ResourceData, m interface{}) utl.SessionContext {
	ctx := getSessionContext(d, m)
	if ctx.ClientType == utl.Global {
		ctx.ClientType = utl.Local
	}
	return ctx
}

func discoveredSiteSchema() *schema.Schema {
	return &schema.Schema{
		Type:         schema.TypeString,
		Optional:     true,
		Description:  "Read this object from the specified discovered site on Global Manager.",
		ValidateFunc: validateID(),
	}
}

// The processor belongs to this lookup only. It cannot change shared client
// state or redirect version discovery and license requests.
func discoveredSiteConnector(m interface{}, site string) (client.Connector, error) {
	if !isPolicyGlobalManager(m) || site == "" || site == "." || site == ".." || !isValidID(site) {
		return nil, fmt.Errorf("discovered_site_id requires a valid site ID on Global Manager")
	}
	prefix := "/discovered-sites/" + url.PathEscape(site)
	return getPolicyConnectorWithHeaders(m, nil, false, true, func(req *http.Request) error {
		if !strings.HasPrefix(req.URL.EscapedPath(), "/policy/api/v1/infra/") {
			return nil
		}
		if req.Method != http.MethodGet || !m.(nsxtClients).supportsFNS() {
			return fmt.Errorf("discovered site reads require NSX 9.2.0 or later")
		}
		return setGMRESTPath(req.URL, prefix)
	}), nil
}

// Prefer an exact display name across all pages over a unique prefix.
// A nil name excludes an object that failed a caller's additional filter.
func lookupPolicyObject[T any](d *schema.ResourceData, kind string, get func(string) (T, error),
	list func(*string) ([]T, *string, error), nameOf func(T) *string) (T, error) {
	var zero T
	if id := d.Get("id").(string); id != "" {
		obj, err := get(id)
		if err != nil {
			return zero, handleDataSourceReadError(d, kind, id, err)
		}
		return obj, nil
	}
	name := d.Get("display_name").(string)
	return lookupPolicyObjectByName(kind, name, list, nameOf)
}

// A configured is_default=false must be distinguished from an omitted filter.
func lookupPolicyObjectWithDefault[T any](d *schema.ResourceData, kind string, get func(string) (T, error),
	list func(*string) ([]T, *string, error), nameOf func(T) *string, defaultOf func(T) *bool) (T, error) {
	if value, configured := d.GetOkExists("is_default"); configured && d.Get("id") == "" && d.Get("display_name") == "" {
		return lookupPolicyObjectByName(kind+" is_default", strconv.FormatBool(value.(bool)), list, func(item T) *string {
			flag := defaultOf(item)
			return strPtr(strconv.FormatBool(flag != nil && *flag))
		})
	}
	return lookupPolicyObject(d, kind, get, list, nameOf)
}

func lookupPolicyObjectByName[T any](kind, name string, list func(*string) ([]T, *string, error),
	nameOf func(T) *string) (T, error) {
	var zero, match T
	if name == "" && kind != "GatewayConnection" {
		return zero, fmt.Errorf("error obtaining %s ID or name during read", kind)
	}
	var cursor *string
	seen := make(map[string]bool)
	exact, count := false, 0
	for {
		items, next, err := list(cursor)
		if err != nil {
			return zero, handleListError(kind, err)
		}
		for _, item := range items {
			candidate := nameOf(item)
			if candidate == nil || !strings.HasPrefix(*candidate, name) {
				continue
			}
			if *candidate == name && !exact {
				exact, count = true, 0
			}
			if !exact || *candidate == name {
				match = item
				count++
			}
		}
		if next == nil || *next == "" {
			break
		}
		if seen[*next] {
			return zero, fmt.Errorf("repeated cursor listing %s", kind)
		}
		seen[*next], cursor = true, next
	}
	if count == 0 {
		return zero, fmt.Errorf("%s with name %q was not found", kind, name)
	}
	if count > 1 {
		return zero, fmt.Errorf("found multiple %ss matching %q", kind, name)
	}
	return match, nil
}

func setLookupResult(d *schema.ResourceData, id, name, description, path *string) error {
	if id == nil || *id == "" {
		return fmt.Errorf("NSX returned an object without an ID")
	}
	d.SetId(*id)
	d.Set("display_name", name)
	d.Set("description", description)
	return d.Set("path", path)
}
