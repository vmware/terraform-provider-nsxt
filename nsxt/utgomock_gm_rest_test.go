//go:build unittest

// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package nsxt

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	api "github.com/vmware/go-vmware-nsxt"
	"github.com/vmware/terraform-provider-nsxt/nsxt/util"
)

func gmTestClient(t *testing.T, handle http.HandlerFunc) nsxtClients {
	t.Helper()
	old := util.NsxVersion
	util.NsxVersion = "9.2.0"
	t.Cleanup(func() { util.NsxVersion = old })
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer test", r.Header.Get("Authorization"))
		assert.Equal(t, "test-session", r.Header.Get("Cookie"))
		assert.Equal(t, "test-xsrf", r.Header.Get("X-XSRF-TOKEN"))
		w.Header().Set("Content-Type", "application/json")
		handle(w, r)
	}))
	t.Cleanup(server.Close)
	return nsxtClients{Host: server.URL, PolicyHTTPClient: server.Client(), PolicyGlobalManager: true,
		CommonConfig:     commonProviderConfig{BearerToken: "test", MaxRetries: 2, RetryStatusCodes: []int{503}},
		NsxtClientConfig: &api.Configuration{DefaultHeader: map[string]string{"Cookie": "test-session", "X-XSRF-TOKEN": "test-xsrf"}}}
}

func TestUnitNsxt_GMRESTLifecycle(t *testing.T) {
	const project = "/orgs/default/projects/p"
	for _, tc := range []struct {
		name, path, id, update string
		resource, source       *schema.Resource
	}{
		{"project", project, "p", "PATCH", resourceNsxtPolicyProject(), dataSourceNsxtPolicyProject()},
		{"vpc", project + "/vpcs/v", "v", "PUT", resourceNsxtVpc(), dataSourceNsxtVPC()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var step atomic.Int32
			methods := []string{"GET", "PATCH", "GET", "GET", tc.update, "GET", "DELETE", "GET"}
			m := gmTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				i := int(step.Add(1)) - 1
				if i >= len(methods) {
					t.Errorf("unexpected request %s", r.URL)
					w.WriteHeader(400)
					return
				}
				assert.Equal(t, methods[i], r.Method)
				assert.Equal(t, "/global-manager/api/v1"+tc.path, r.URL.Path)
				if i == 0 || i == 7 {
					w.WriteHeader(404)
					fmt.Fprint(w, `{"error_code":600,"error_message":"not found"}`)
					return
				}
				if r.Method == "PATCH" || r.Method == "PUT" {
					var body map[string]any
					assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
					assert.Equal(t, "test", body["display_name"])
					assert.NotContains(t, body, "vpc_deployment_scope")
					if r.Method == "PUT" {
						assert.Equal(t, float64(3), body["_revision"])
					}
				}
				if r.Method == "GET" || r.Method == "PUT" {
					fmt.Fprintf(w, `{"id":%q,"path":%q,"display_name":"test","_revision":3,"ip_address_type":"IPV4"}`, tc.id, tc.path)
				}
			})
			input := map[string]any{"display_name": "test", "nsx_id": tc.id}
			lookup := map[string]any{"id": tc.id}
			if tc.name == "vpc" {
				ctx := []any{map[string]any{"project_id": "p"}}
				input["context"], lookup["context"] = ctx, ctx
			}
			d := schema.TestResourceDataRaw(t, tc.resource.Schema, input)
			require.NoError(t, tc.resource.Create(d, m))
			require.Equal(t, tc.path, d.Get("path"))
			ds := schema.TestResourceDataRaw(t, tc.source.Schema, lookup)
			require.NoError(t, tc.source.Read(ds, m))
			require.Equal(t, tc.id, ds.Id())
			require.NoError(t, tc.resource.Update(d, m))
			require.NoError(t, tc.resource.Delete(d, m))
			require.NoError(t, tc.resource.Read(d, m))
			require.Empty(t, d.Id())
			require.Equal(t, int32(len(methods)), step.Load())
		})
	}
}

func TestUnitNsxt_GMRESTDiscoveredSites(t *testing.T) {
	for route, ds := range map[string]*schema.Resource{
		"limits":                        dataSourceNsxtPolicyIPBlockQuota(),
		"ip-blocks":                     dataSourceNsxtPolicyIPBlock(),
		"distributed-vlan-connections":  dataSourceNsxtPolicyDistributedVlanConnection(),
		"distributed-vxlan-connections": dataSourceNsxtPolicyDistributedVxlanConnection(),
		"route-controllers":             dataSourceNsxtPolicyRouteController(),
		"gateway-connections":           dataSourceNsxtPolicyGatewayConnection(),
		"tier-0s":                       dataSourceNsxtPolicyTier0Gateway(),
	} {
		t.Run(route, func(t *testing.T) {
			path := "/discovered-sites/site A/infra/" + route
			var calls atomic.Int32
			m := gmTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "GET", r.Method)
				assert.Equal(t, "/global-manager/api/v1"+path, r.URL.Path)
				switch calls.Add(1) {
				case 1:
					w.WriteHeader(503)
					fmt.Fprint(w, `{"error_message":"retry"}`)
				case 2:
					fmt.Fprint(w, `{"results":[{"id":"a","display_name":"test-other"}],"cursor":"next"}`)
				default:
					assert.Equal(t, "next", r.URL.Query().Get("cursor"))
					fmt.Fprintf(w, `{"results":[{"id":"b","display_name":"test","path":%q}]}`, path+"/b")
				}
			})
			d := schema.TestResourceDataRaw(t, ds.Schema, map[string]any{"discovered_site_id": "site A", "display_name": "test"})
			require.NoError(t, ds.Read(d, m))
			require.Equal(t, "b", d.Id())
			require.Equal(t, path+"/b", d.Get("path"))
			require.True(t, isPolicyPath(path+"/b"))
			require.Equal(t, int32(3), calls.Load())
		})
	}
}

func TestUnitNsxt_GMRESTProjectLookups(t *testing.T) {
	const projects = "/global-manager/api/v1/orgs/default/projects"
	m := gmTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case projects:
			fmt.Fprint(w, `{"results":[{"id":"p","display_name":"project"}]}`)
		case projects + "/p/vpcs":
			fmt.Fprint(w, `{"results":[{"id":"v","display_name":"vpc"}]}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(400)
		}
	})
	project := dataSourceNsxtPolicyProject()
	d := schema.TestResourceDataRaw(t, project.Schema, map[string]any{"display_name": "proj"})
	require.NoError(t, project.Read(d, m))
	require.Equal(t, "p", d.Id())
	vpc := dataSourceNsxtVPC()
	v := schema.TestResourceDataRaw(t, vpc.Schema, map[string]any{"display_name": "vpc", "context": []any{map[string]any{"project_id": d.Id()}}})
	require.NoError(t, vpc.Read(v, m))
	require.Equal(t, "v", v.Id())
}

func TestUnitNsxt_GMRESTIsolation(t *testing.T) {
	m := gmTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/policy/api/v1/orgs/default/projects/p", r.URL.Path)
		fmt.Fprint(w, `{"id":"p","display_name":"test"}`)
	})
	ds := dataSourceNsxtPolicyProject()
	d := schema.TestResourceDataRaw(t, ds.Schema, map[string]any{"id": "p"})
	_, err := discoveredSiteConnector(m, "../other")
	require.Error(t, err)
	project := resourceNsxtPolicyProject()
	configured := schema.TestResourceDataRaw(t, project.Schema, map[string]any{
		"display_name":             "test",
		"default_security_profile": []any{map[string]any{"north_south_firewall": []any{map[string]any{"enabled": true}}}},
	})
	require.ErrorContains(t, project.Create(configured, m), "default_security_profile")
	util.NsxVersion = "9.1.0"
	require.Error(t, ds.Read(d, m))
	m.PolicyGlobalManager = false
	require.NoError(t, ds.Read(d, m))
	_, err = discoveredSiteConnector(m, "a")
	require.Error(t, err)
	req := httptest.NewRequest("GET", "/policy/api/v1/orgs/default/projects/p/infra/tier-1s", nil)
	require.NoError(t, m.routeGMProjectRequest(req))
	require.Equal(t, "/policy/api/v1/orgs/default/projects/p/infra/tier-1s", req.URL.Path)
}

func TestUnitNsxt_GMRESTGatewayProject(t *testing.T) {
	const tier0 = "/discovered-sites/east/infra/tier-0s/t0"
	const connection = "/global-infra/gateway-connections/gc"
	const span = "/global-infra/policy-spans/tenant"
	const project = "/orgs/default/projects/p"
	const base = "/global-manager/api/v1"
	var created, updated, deleted, assigned atomic.Bool
	m := gmTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if r.Method == "PATCH" || r.Method == "PUT" {
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		}
		switch r.Method + " " + r.URL.Path {
		case "GET " + base + tier0:
			fmt.Fprintf(w, `{"id":"t0","display_name":"east-t0","path":%q}`, tier0)
		case "GET " + base + connection:
			if !created.Load() || deleted.Load() {
				w.WriteHeader(404)
				fmt.Fprint(w, `{"error_message":"missing"}`)
				return
			}
			fmt.Fprintf(w, `{"id":"gc","display_name":"gc","path":%q,"tier0_path":%q,"policy_span_path":%q,"_revision":2}`, connection, tier0, span)
		case "PATCH " + base + connection, "PUT " + base + connection:
			assert.Equal(t, tier0, body["tier0_path"])
			assert.Equal(t, span, body["policy_span_path"])
			if r.Method == "PUT" {
				assert.Equal(t, float64(2), body["_revision"])
				updated.Store(true)
				fmt.Fprint(w, `{"id":"gc","_revision":3}`)
			} else {
				created.Store(true)
			}
		case "GET " + base + "/global-infra/gateway-connections":
			fmt.Fprintf(w, `{"results":[{"id":"gc","display_name":"gc","path":%q,"tier0_path":%q}]}`, connection, tier0)
		case "GET " + base + project:
			if !assigned.Load() {
				w.WriteHeader(404)
				fmt.Fprint(w, `{"error_message":"missing"}`)
				return
			}
			fmt.Fprintf(w, `{"id":"p","path":%q,"tgw_external_connections":[%q]}`, project, connection)
		case "PATCH " + base + project:
			assert.Equal(t, []any{connection}, body["tgw_external_connections"])
			assigned.Store(true)
		case "DELETE " + base + connection:
			deleted.Store(true)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			w.WriteHeader(400)
		}
	})
	m.PolicyVersion = "9.2.0"
	t0 := dataSourceNsxtPolicyTier0Gateway()
	td := schema.TestResourceDataRaw(t, t0.Schema, map[string]any{"id": "t0", "discovered_site_id": "east"})
	require.NoError(t, t0.Read(td, m))
	gc := resourceNsxtPolicyGatewayConnection()
	gd := schema.TestResourceDataRaw(t, gc.Schema, map[string]any{"nsx_id": "gc", "display_name": "gc", "tier0_path": td.Get("path"), "policy_span_path": span})
	require.NoError(t, gc.Create(gd, m))
	require.Equal(t, connection, gd.Get("path"))
	require.Equal(t, span, gd.Get("policy_span_path"))
	require.NoError(t, gc.Update(gd, m))
	require.True(t, updated.Load())
	lookup := dataSourceNsxtPolicyGatewayConnection()
	ld := schema.TestResourceDataRaw(t, lookup.Schema, map[string]any{"display_name": "gc", "tier0_path": tier0})
	require.NoError(t, lookup.Read(ld, m))
	require.Equal(t, connection, ld.Get("path"))
	pr := resourceNsxtPolicyProject()
	pd := schema.TestResourceDataRaw(t, pr.Schema, map[string]any{"nsx_id": "p", "display_name": "p", "tgw_external_connections": []any{gd.Get("path")}})
	require.NoError(t, pr.Create(pd, m))
	require.Equal(t, []any{connection}, pd.Get("tgw_external_connections"))
	require.NoError(t, gc.Delete(gd, m))
	require.True(t, deleted.Load())
}

func TestUnitNsxt_GMPolicyResources(t *testing.T) {
	const span = "/global-infra/policy-spans/east"
	const controller = "/discovered-sites/east/infra/route-controllers/rc"
	for _, tc := range []struct {
		route            string
		resource, source *schema.Resource
	}{
		{"ip-blocks", resourceNsxtPolicyIPBlock(), dataSourceNsxtPolicyIPBlock()},
		{"limits", resourceNsxtPolicyIpBlockQuota(), dataSourceNsxtPolicyIPBlockQuota()},
		{"shares", resourceNsxtPolicyShare(), dataSourceNsxtPolicyShare()},
		{"shares/parent/resources", resourceNsxtPolicySharedResource(), nil},
		{"/orgs/default/projects/p/infra/ip-blocks", resourceNsxtPolicyIPBlock(), dataSourceNsxtPolicyIPBlock()},
		{"/orgs/default/projects/p/infra/limits", resourceNsxtPolicyIpBlockQuota(), dataSourceNsxtPolicyIPBlockQuota()},
		{"distributed-vlan-connections", resourceNsxtPolicyDistributedVlanConnection(), dataSourceNsxtPolicyDistributedVlanConnection()},
		{"distributed-vxlan-connections", resourceNsxtPolicyDistributedVxlanConnection(), dataSourceNsxtPolicyDistributedVxlanConnection()},
	} {
		t.Run(tc.route, func(t *testing.T) {
			collection := "/global-infra/" + tc.route
			path := collection + "/c"
			kind := tc.route
			project := strings.HasPrefix(kind, "/orgs/")
			if project {
				collection = kind
				path = collection + "/c"
				kind = strings.TrimPrefix(kind, "/orgs/default/projects/p/infra/")
			}
			hasSpan := !strings.HasPrefix(kind, "shares")
			var stored map[string]any
			var lock sync.Mutex
			m := gmTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				lock.Lock()
				defer lock.Unlock()
				if r.URL.Path == "/global-manager/api/v1"+collection {
					assert.Equal(t, "GET", r.Method)
					assert.NoError(t, json.NewEncoder(w).Encode(map[string]any{"results": []any{stored}}))
					return
				}
				assert.Equal(t, "/global-manager/api/v1"+path, r.URL.Path)
				switch r.Method {
				case "GET":
					if stored == nil {
						w.WriteHeader(404)
						fmt.Fprint(w, `{"error_message":"not found"}`)
						return
					}
				case "PATCH", "PUT":
					var body map[string]any
					if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&body)) {
						w.WriteHeader(400)
						return
					}
					if hasSpan {
						assert.Equal(t, span, body["policy_span_path"])
					} else {
						assert.NotContains(t, body, "policy_span_path")
					}
					switch kind {
					case "ip-blocks":
						assert.Equal(t, "192.0.2.0/24", body["cidr"])
					case "limits":
						assert.NotNil(t, body["quota"])
					case "shares/parent/resources":
						assert.Len(t, body["resource_objects"], 1)
					case "distributed-vxlan-connections":
						assert.Equal(t, controller, body["route_controller_path"])
						assert.Equal(t, float64(5000), body["l3_vni"])
						assert.Len(t, body["route_targets"], 1)
					case "distributed-vlan-connections":
						assert.Equal(t, float64(12), body["vlan_id"])
					}
					if r.Method == "PUT" {
						assert.Equal(t, float64(1), body["_revision"])
						assert.Equal(t, "updated", body["description"])
					}
					stored = body
					stored["id"], stored["path"], stored["_revision"] = "c", path, 1
					if r.Method == "PATCH" && kind != "limits" {
						return
					}
				case "DELETE":
					stored = nil
					return
				default:
					t.Errorf("unexpected method %s", r.Method)
					w.WriteHeader(400)
					return
				}
				assert.NoError(t, json.NewEncoder(w).Encode(stored))
			})
			input := map[string]any{"nsx_id": "c", "display_name": "test"}
			if hasSpan {
				input["policy_span_path"] = span
			}
			if project {
				input["context"] = []any{map[string]any{"project_id": "p"}}
			}
			switch kind {
			case "ip-blocks":
				input["cidr"] = "192.0.2.0/24"
				input["visibility"] = "EXTERNAL"
			case "limits":
				input["quota"] = []any{map[string]any{"ip_block_visibility": "EXTERNAL", "ip_block_address_type": "IPV4", "other_cidrs": []any{map[string]any{"total_count": 4}}}}
			case "shares":
				input["shared_with"] = []any{"/orgs/default/projects/p"}
			case "shares/parent/resources":
				input["share_path"] = "/global-infra/shares/parent"
				input["resource_object"] = []any{map[string]any{"resource_path": "/global-infra/ip-blocks/b"}}
			case "distributed-vxlan-connections":
				input["route_controller_path"] = controller
				input["l3_vni"] = 5000
				input["route_distinguisher"] = "65001:100"
				input["route_target"] = []any{map[string]any{"import_targets": []any{"65001:100"}, "export_targets": []any{"65001:200"}}}
			case "distributed-vlan-connections":
				input["vlan_id"] = 12
			}
			d := schema.TestResourceDataRaw(t, tc.resource.Schema, input)
			require.NoError(t, tc.resource.Create(d, m))
			require.Equal(t, path, d.Get("path"))
			require.ErrorContains(t, tc.resource.Create(schema.TestResourceDataRaw(t, tc.resource.Schema, input), m), "already exists")
			for _, filter := range []map[string]any{{"display_name": "test"}, {"id": "c"}} {
				if tc.source == nil {
					break
				}
				if project {
					filter["context"] = input["context"]
				}
				ds := schema.TestResourceDataRaw(t, tc.source.Schema, filter)
				require.NoError(t, tc.source.Read(ds, m))
				require.Equal(t, path, ds.Get("path"))
			}
			imported := schema.TestResourceDataRaw(t, tc.resource.Schema, map[string]any{})
			imported.SetId(path)
			_, err := tc.resource.Importer.State(imported, m)
			require.NoError(t, err)
			require.NoError(t, tc.resource.Read(imported, m))
			if hasSpan {
				require.Equal(t, span, imported.Get("policy_span_path"))
			}
			require.NoError(t, d.Set("description", "updated"))
			require.NoError(t, tc.resource.Update(d, m))
			require.Equal(t, "updated", d.Get("description"))
			require.NoError(t, tc.resource.Delete(d, m))
			require.NoError(t, tc.resource.Read(d, m))
			require.Empty(t, d.Id())
		})
	}
}
