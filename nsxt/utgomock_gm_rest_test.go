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
	const span = "/global-infra/policy-spans/london"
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
			if tc.name == "project" {
				methods = []string{"GET", "PATCH", "GET", "GET", "GET", tc.update, "GET", "DELETE", "GET"}
			}
			m := gmTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				i := int(step.Add(1)) - 1
				if i >= len(methods) {
					t.Errorf("unexpected request %s", r.URL)
					w.WriteHeader(400)
					return
				}
				assert.Equal(t, methods[i], r.Method)
				assert.Equal(t, "/global-manager/api/v1"+tc.path, r.URL.Path)
				if i == 0 || i == len(methods)-1 {
					w.WriteHeader(404)
					fmt.Fprint(w, `{"error_code":600,"error_message":"not found"}`)
					return
				}
				if r.Method == "PATCH" || r.Method == "PUT" {
					var body map[string]any
					assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
					assert.Equal(t, "test", body["display_name"])
					assert.NotContains(t, body, "vpc_deployment_scope")
					if tc.name == "project" {
						assert.Equal(t, span, body["policy_span_path"])
					}
					if r.Method == "PUT" {
						assert.Equal(t, float64(3), body["_revision"])
					}
				}
				if r.Method == "GET" || r.Method == "PUT" {
					if tc.name == "project" {
						fmt.Fprintf(w, `{"id":%q,"path":%q,"display_name":"test","_revision":3,"policy_span_path":%q}`, tc.id, tc.path, span)
					} else {
						fmt.Fprintf(w, `{"id":%q,"path":%q,"display_name":"test","_revision":3,"ip_address_type":"IPV4"}`, tc.id, tc.path)
					}
				}
			})
			input := map[string]any{"display_name": "test", "nsx_id": tc.id}
			lookup := map[string]any{"id": tc.id}
			if tc.name == "vpc" {
				ctx := []any{map[string]any{"project_id": "p"}}
				input["context"], lookup["context"] = ctx, ctx
			} else {
				input["policy_span_path"] = span
			}
			d := schema.TestResourceDataRaw(t, tc.resource.Schema, input)
			require.NoError(t, tc.resource.Create(d, m))
			require.Equal(t, tc.path, d.Get("path"))
			ds := schema.TestResourceDataRaw(t, tc.source.Schema, lookup)
			require.NoError(t, tc.source.Read(ds, m))
			require.Equal(t, tc.id, ds.Id())
			if tc.name == "project" {
				imported := schema.TestResourceDataRaw(t, tc.resource.Schema, map[string]any{})
				imported.SetId(tc.id)
				_, err := tc.resource.Importer.State(imported, m)
				require.NoError(t, err)
				require.NoError(t, tc.resource.Read(imported, m))
				require.Equal(t, span, imported.Get("policy_span_path"))
				d = imported
			}
			require.NoError(t, tc.resource.Update(d, m))
			require.NoError(t, tc.resource.Delete(d, m))
			require.NoError(t, tc.resource.Read(d, m))
			require.Empty(t, d.Id())
			require.Equal(t, int32(len(methods)), step.Load())
		})
	}
}

func TestUnitNsxt_GMRESTVpcServiceProfile(t *testing.T) {
	const project = "/orgs/default/projects/p"
	const profilePath = project + "/vpc-service-profiles/profile"
	const vpcPath = project + "/vpcs/vpc"
	var step atomic.Int32
	requests := []struct {
		method, path string
		status       int
	}{
		{"GET", profilePath, 404},
		{"PATCH", profilePath, 200},
		{"GET", profilePath, 200},
		{"PUT", profilePath, 200},
		{"GET", profilePath, 200},
		{"GET", vpcPath, 404},
		{"PATCH", vpcPath, 200},
		{"GET", vpcPath, 200},
		{"DELETE", vpcPath, 200},
		{"DELETE", profilePath, 200},
	}
	m := gmTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		i := int(step.Add(1)) - 1
		if i >= len(requests) {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		want := requests[i]
		assert.Equal(t, want.method, r.Method)
		assert.Equal(t, "/global-manager/api/v1"+want.path, r.URL.Path)
		if want.status == http.StatusNotFound {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"error_code":600,"error_message":"not found"}`)
			return
		}
		if want.path == vpcPath {
			if r.Method == http.MethodPatch {
				var body map[string]any
				assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
				assert.Equal(t, profilePath, body["vpc_service_profile"])
			}
			if r.Method == http.MethodGet {
				fmt.Fprintf(w, `{"id":"vpc","path":%q,"display_name":"vpc","vpc_service_profile":%q}`, vpcPath, profilePath)
			}
		} else if r.Method == http.MethodGet || r.Method == http.MethodPut {
			fmt.Fprintf(w, `{"id":"profile","path":%q,"display_name":"profile","_revision":1}`, profilePath)
		}
	})

	ctx := []any{map[string]any{"project_id": "p"}}
	profile := resourceNsxtVpcServiceProfile()
	p := schema.TestResourceDataRaw(t, profile.Schema, map[string]any{
		"nsx_id": "profile", "display_name": "profile", "context": ctx,
	})
	require.NoError(t, profile.Create(p, m))
	require.Equal(t, profilePath, p.Get("path"))
	require.NoError(t, profile.Update(p, m))

	vpc := resourceNsxtVpc()
	v := schema.TestResourceDataRaw(t, vpc.Schema, map[string]any{
		"nsx_id": "vpc", "display_name": "vpc", "context": ctx, "vpc_service_profile": p.Get("path"),
	})
	require.NoError(t, vpc.Create(v, m))
	require.Equal(t, profilePath, v.Get("vpc_service_profile"))
	require.NoError(t, vpc.Delete(v, m))
	require.NoError(t, profile.Delete(p, m))
	require.Equal(t, int32(len(requests)), step.Load())
}

func TestUnitNsxt_GMRESTVpcServiceProfileLookup(t *testing.T) {
	const collection = "/orgs/default/projects/p/vpc-service-profiles"
	const endpoint = "/global-manager/api/v1" + collection
	const profile = `{"id":"sp","display_name":"profile","description":"London","is_default":false,"path":"` + collection + `/sp"}`
	var gets, lists atomic.Int32
	m := gmTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		switch r.URL.Path {
		case endpoint + "/sp":
			gets.Add(1)
			fmt.Fprint(w, profile)
		case endpoint:
			lists.Add(1)
			if r.URL.Query().Get("cursor") == "next" {
				fmt.Fprintf(w, `{"results":[%s]}`, profile)
				return
			}
			fmt.Fprint(w, `{"results":[{"id":"default","display_name":"profile-default","is_default":true}],"cursor":"next"}`)
		default:
			t.Errorf("unexpected service profile lookup %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	source := dataSourceNsxtVpcServiceProfile()
	for _, filter := range []map[string]any{{"id": "sp"}, {"display_name": "profile"}, {"is_default": false}, {"is_default": true}} {
		filter["context"] = []any{map[string]any{"project_id": "p"}}
		ds := schema.TestResourceDataRaw(t, source.Schema, filter)
		require.NoError(t, source.Read(ds, m))
		if filter["is_default"] == true {
			require.Equal(t, "default", ds.Id())
			require.Equal(t, true, ds.Get("is_default"))
			continue
		}
		require.Equal(t, "sp", ds.Id())
		require.Equal(t, "profile", ds.Get("display_name"))
		require.Equal(t, "London", ds.Get("description"))
		require.Equal(t, collection+"/sp", ds.Get("path"))
		require.Equal(t, false, ds.Get("is_default"))
	}
	require.Equal(t, int32(1), gets.Load())
	require.Equal(t, int32(6), lists.Load())
}

func TestUnitNsxt_GMRESTTransitGateway(t *testing.T) {
	const collection = "/orgs/default/projects/p/transit-gateways"
	const path = collection + "/tgw"
	const span = "/discovered-sites/london/infra/network-spans/default--site"
	requests := []struct {
		method, path string
	}{
		{"GET", path}, {"PATCH", path}, {"GET", path},
		{"PATCH", path}, {"GET", path}, {"GET", path},
		{"GET", path}, {"GET", collection}, {"GET", collection},
		{"DELETE", path}, {"GET", path},
	}
	var step atomic.Int32
	m := gmTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		i := int(step.Add(1)) - 1
		if i >= len(requests) {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		assert.Equal(t, requests[i].method, r.Method)
		assert.Equal(t, "/global-manager/api/v1"+requests[i].path, r.URL.Path)
		if i == 0 || i == len(requests)-1 {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"error_code":600,"error_message":"not found"}`)
			return
		}
		description, revision := "created", 1
		if i >= 3 {
			description, revision = "updated", 2
		}
		if r.Method == http.MethodPatch {
			var body map[string]any
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			assert.Equal(t, description, body["description"])
			assert.Equal(t, []any{"100.87.0.0/21"}, body["transit_subnets"])
			assert.Equal(t, map[string]any{"type": "ClusterBasedSpan", "span_path": span}, body["span"])
			assert.NotContains(t, body, "children")
			if i == 3 {
				assert.Equal(t, float64(1), body["_revision"])
			}
			return
		}
		item := fmt.Sprintf(`{"id":"tgw","display_name":"gateway","description":%q,"path":%q,"_revision":%d,
			"is_default":false,"transit_subnets":["100.87.0.0/21"],"span":{"type":"ClusterBasedSpan","span_path":%q}}`,
			description, path, revision, span)
		if r.URL.Path == "/global-manager/api/v1"+collection {
			fmt.Fprintf(w, `{"results":[%s]}`, item)
		} else if r.Method == http.MethodGet {
			fmt.Fprint(w, item)
		}
	})

	ctx := []any{map[string]any{"project_id": "p"}}
	res := resourceNsxtPolicyTransitGateway()
	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"nsx_id": "tgw", "display_name": "gateway", "description": "created", "context": ctx,
		"transit_subnets": []any{"100.87.0.0/21"},
		"span":            []any{map[string]any{"cluster_based_span": []any{map[string]any{"span_path": span}}}},
	})
	require.NoError(t, res.Create(d, m))
	require.Equal(t, path, d.Get("path"))
	require.NoError(t, d.Set("description", "updated"))
	require.NoError(t, res.Update(d, m))
	require.Equal(t, 2, d.Get("revision"))

	imported := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	imported.SetId(path)
	_, err := res.Importer.State(imported, m)
	require.NoError(t, err)
	require.NoError(t, res.Read(imported, m))
	require.Equal(t, ctx, imported.Get("context"))
	require.Equal(t, span, imported.Get("span.0.cluster_based_span.0.span_path"))
	require.Equal(t, []any{"100.87.0.0/21"}, imported.Get("transit_subnets"))

	source := dataSourceNsxtPolicyTransitGateway()
	for _, filter := range []map[string]any{{"id": "tgw"}, {"display_name": "gateway"}, {"is_default": false}} {
		filter["context"] = ctx
		ds := schema.TestResourceDataRaw(t, source.Schema, filter)
		require.NoError(t, source.Read(ds, m))
		require.Equal(t, "tgw", ds.Id())
		require.Equal(t, path, ds.Get("path"))
		require.Equal(t, "updated", ds.Get("description"))
		require.Equal(t, false, ds.Get("is_default"))
	}
	require.NoError(t, res.Delete(d, m))
	require.NoError(t, res.Read(d, m))
	require.Empty(t, d.Id())
	require.Equal(t, int32(len(requests)), step.Load())
}

func TestUnitNsxt_GMRESTVpcConnectivityProfile(t *testing.T) {
	const project = "/orgs/default/projects/p"
	const collection = project + "/vpc-connectivity-profiles"
	const path = collection + "/cp"
	const gateway = project + "/transit-gateways/tgw"
	const prefix = "/global-manager/api/v1"
	var mu sync.Mutex
	var item map[string]any
	m := gmTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodGet && r.URL.Path == prefix+collection {
			if r.URL.Query().Get("cursor") == "next" {
				assert.NoError(t, json.NewEncoder(w).Encode(map[string]any{"results": []any{item}}))
				return
			}
			fmt.Fprint(w, `{"results":[{"id":"default","display_name":"default","is_default":true}],"cursor":"next"}`)
			return
		}
		assert.Equal(t, prefix+path, r.URL.Path)
		switch r.Method {
		case http.MethodGet:
			if item == nil {
				w.WriteHeader(http.StatusNotFound)
				fmt.Fprint(w, `{"error_code":600,"error_message":"not found"}`)
				return
			}
			assert.NoError(t, json.NewEncoder(w).Encode(item))
		case http.MethodPatch, http.MethodPut:
			var body map[string]any
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			assert.Equal(t, gateway, body["transit_gateway_path"])
			body["id"], body["path"], body["is_default"] = "cp", path, false
			if r.Method == http.MethodPut {
				assert.Equal(t, float64(1), body["_revision"])
				body["_revision"] = 2
				assert.NoError(t, json.NewEncoder(w).Encode(body))
			} else {
				body["_revision"] = 1
			}
			item = body
		case http.MethodDelete:
			item = nil
		default:
			t.Errorf("unexpected method %s", r.Method)
		}
	})

	ctx := []any{map[string]any{"project_id": "p"}}
	res := resourceNsxtVpcConnectivityProfile()
	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"nsx_id": "cp", "display_name": "profile", "context": ctx, "transit_gateway_path": gateway,
	})
	require.NoError(t, res.Create(d, m))
	require.Equal(t, path, d.Get("path"))
	require.NoError(t, d.Set("description", "updated"))
	require.NoError(t, res.Update(d, m))
	require.Equal(t, 2, d.Get("revision"))

	imported := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	imported.SetId(path)
	_, err := res.Importer.State(imported, m)
	require.NoError(t, err)
	require.NoError(t, res.Read(imported, m))
	require.Equal(t, ctx, imported.Get("context"))
	require.Equal(t, gateway, imported.Get("transit_gateway_path"))

	source := dataSourceNsxtVpcConnectivityProfile()
	for _, filter := range []map[string]any{{"id": "cp"}, {"display_name": "profile"}, {"is_default": false}, {"is_default": true}} {
		filter["context"] = ctx
		ds := schema.TestResourceDataRaw(t, source.Schema, filter)
		require.NoError(t, source.Read(ds, m))
		if filter["is_default"] == true {
			require.Equal(t, "default", ds.Id())
			require.Equal(t, true, ds.Get("is_default"))
			continue
		}
		require.Equal(t, "cp", ds.Id())
		require.Equal(t, path, ds.Get("path"))
		require.Equal(t, "updated", ds.Get("description"))
		require.Equal(t, false, ds.Get("is_default"))
	}
	require.NoError(t, res.Delete(d, m))
	require.NoError(t, res.Read(d, m))
	require.Empty(t, d.Id())
}

func TestUnitNsxt_GMRESTVpcSubnetLookup(t *testing.T) {
	const collection = "/orgs/default/projects/p/vpcs/v/subnets"
	const endpoint = "/global-manager/api/v1" + collection
	const path = collection + "/subnet"
	const subnet = `{"id":"subnet","display_name":"private","description":"London","path":"` + path + `"}`
	var gets, lists atomic.Int32
	m := gmTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		switch r.URL.Path {
		case endpoint + "/subnet":
			gets.Add(1)
			fmt.Fprint(w, subnet)
		case endpoint:
			lists.Add(1)
			if r.URL.Query().Get("cursor") == "next" {
				fmt.Fprintf(w, `{"results":[%s]}`, subnet)
				return
			}
			fmt.Fprint(w, `{"results":[{"id":"other","display_name":"private-other"}],"cursor":"next"}`)
		default:
			t.Errorf("unexpected VPC subnet lookup %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	source := dataSourceNsxtVpcSubnet()
	for _, filter := range []map[string]any{{"id": "subnet"}, {"display_name": "private"}} {
		filter["context"] = []any{map[string]any{"project_id": "p", "vpc_id": "v"}}
		d := schema.TestResourceDataRaw(t, source.Schema, filter)
		require.NoError(t, source.Read(d, m))
		require.Equal(t, "subnet", d.Id())
		require.Equal(t, "private", d.Get("display_name"))
		require.Equal(t, "London", d.Get("description"))
		require.Equal(t, path, d.Get("path"))
	}
	require.Equal(t, int32(1), gets.Load())
	require.Equal(t, int32(2), lists.Load())
}

func TestUnitNsxt_GMRESTCentralizedNetworkAttachment(t *testing.T) {
	const project = "/orgs/default/projects/p"
	const subnetPath = project + "/vpcs/vpc/subnets/subnet"
	const collection = project + "/centralized-network-attachments"
	const attachmentPath = collection + "/attachment"
	requests := []struct {
		method, path string
		status       int
	}{
		{"GET", subnetPath, 404}, {"PATCH", subnetPath, 200}, {"GET", subnetPath, 200},
		{"GET", attachmentPath, 404}, {"PATCH", attachmentPath, 200}, {"GET", attachmentPath, 200},
		{"PUT", attachmentPath, 200}, {"GET", attachmentPath, 200}, {"GET", attachmentPath, 200},
		{"GET", attachmentPath, 200}, {"GET", collection, 200}, {"GET", collection, 200},
		{"DELETE", attachmentPath, 200}, {"GET", subnetPath + "/ports", 200}, {"DELETE", subnetPath, 200},
	}
	var step atomic.Int32
	m := gmTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		i := int(step.Add(1)) - 1
		if i >= len(requests) {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		want := requests[i]
		assert.Equal(t, want.method, r.Method)
		assert.Equal(t, "/global-manager/api/v1"+want.path, r.URL.Path)
		if want.status == http.StatusNotFound {
			w.WriteHeader(want.status)
			fmt.Fprint(w, `{"error_code":600,"error_message":"not found"}`)
			return
		}
		if r.Method == http.MethodPatch || r.Method == http.MethodPut {
			var body map[string]any
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			if want.path == subnetPath {
				assert.Equal(t, []any{"192.168.55.0/26"}, body["ip_addresses"])
			} else {
				assert.Equal(t, subnetPath, body["subnet_path"])
				assert.Equal(t, true, body["private_network_attachment"])
				if r.Method == http.MethodPut {
					assert.Equal(t, "updated", body["description"])
					assert.Equal(t, float64(1), body["_revision"])
				}
			}
		}
		switch {
		case r.Method == http.MethodPatch || r.Method == http.MethodDelete:
			return
		case want.path == subnetPath:
			fmt.Fprintf(w, `{"id":"subnet","display_name":"subnet","path":%q,"access_mode":"Private","ip_addresses":["192.168.55.0/26"]}`, subnetPath)
		case want.path == subnetPath+"/ports":
			fmt.Fprint(w, `{"results":[]}`)
		default:
			desc, revision := "created", 1
			if i >= 6 {
				desc, revision = "updated", 2
			}
			item := fmt.Sprintf(`{"id":"attachment","display_name":"attachment","path":%q,"description":%q,"_revision":%d,"subnet_path":%q,"private_network_attachment":true}`,
				attachmentPath, desc, revision, subnetPath)
			if want.path != collection {
				fmt.Fprint(w, item)
			} else if i == 10 {
				assert.Empty(t, r.URL.Query().Get("cursor"))
				fmt.Fprint(w, `{"results":[],"cursor":"next"}`)
			} else {
				assert.Equal(t, "next", r.URL.Query().Get("cursor"))
				fmt.Fprintf(w, `{"results":[%s]}`, item)
			}
		}
	})

	ctx := []any{map[string]any{"project_id": "p"}}
	subnet := resourceNsxtVpcSubnet()
	s := schema.TestResourceDataRaw(t, subnet.Schema, map[string]any{
		"nsx_id": "subnet", "display_name": "subnet", "access_mode": "Private",
		"ip_addresses": []any{"192.168.55.0/26"},
		"context":      []any{map[string]any{"project_id": "p", "vpc_id": "vpc"}},
	})
	require.NoError(t, subnet.Create(s, m))
	require.Equal(t, subnetPath, s.Get("path"))

	res := resourceNsxtPolicyProjectCentralizedNetworkAttachment()
	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"nsx_id": "attachment", "display_name": "attachment", "description": "created", "context": ctx,
		"subnet_path": s.Get("path"), "private_network_attachment": true,
	})
	require.NoError(t, res.Create(d, m))
	require.Equal(t, attachmentPath, d.Get("path"))
	require.NoError(t, d.Set("description", "updated"))
	require.NoError(t, res.Update(d, m))
	require.Equal(t, 2, d.Get("revision"))

	imported := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	imported.SetId(attachmentPath)
	_, err := res.Importer.State(imported, m)
	require.NoError(t, err)
	require.NoError(t, res.Read(imported, m))
	require.Equal(t, ctx, imported.Get("context"))
	require.Equal(t, subnetPath, imported.Get("subnet_path"))
	require.Equal(t, true, imported.Get("private_network_attachment"))

	source := dataSourceNsxtPolicyProjectCentralizedNetworkAttachment()
	for _, filter := range []map[string]any{{"id": "attachment"}, {"display_name": "attachment"}} {
		filter["context"] = ctx
		ds := schema.TestResourceDataRaw(t, source.Schema, filter)
		require.NoError(t, source.Read(ds, m))
		require.Equal(t, "attachment", ds.Id())
		require.Equal(t, attachmentPath, ds.Get("path"))
		require.Equal(t, "updated", ds.Get("description"))
	}

	require.NoError(t, res.Delete(d, m))
	require.NoError(t, subnet.Delete(s, m))
	require.Equal(t, int32(len(requests)), step.Load())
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
						if project {
							assert.Equal(t, "192.0.2.0/24", body["cidr"])
						} else {
							assert.Equal(t, []any{"192.0.2.0/24"}, body["cidrs"])
							assert.NotContains(t, body, "cidr")
						}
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
				if project {
					input["cidr"] = "192.0.2.0/24"
				} else {
					input["cidrs"] = []any{"192.0.2.0/24"}
				}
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
			if kind == "ip-blocks" {
				if project {
					require.Equal(t, "192.0.2.0/24", imported.Get("cidr"))
					require.Empty(t, imported.Get("cidrs"))
				} else {
					require.Equal(t, []any{"192.0.2.0/24"}, imported.Get("cidrs"))
					require.Empty(t, imported.Get("cidr"))
				}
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
