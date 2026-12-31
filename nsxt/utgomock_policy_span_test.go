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
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/vmware/terraform-provider-nsxt/nsxt/util"
)

func policySpanTestClient(t *testing.T, handler http.HandlerFunc) nsxtClients {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	previousVersion := util.NsxVersion
	util.NsxVersion = "9.1.0"
	t.Cleanup(func() { util.NsxVersion = previousVersion })
	return nsxtClients{
		Host: server.URL, PolicyHTTPClient: server.Client(),
		PolicyGlobalManager: true, PolicyVersion: "9.2.0",
	}
}

func TestUnitNsxt_PolicySpanLifecycle(t *testing.T) {
	const site = "/global-infra/sites/east"
	const secondSite = "/global-infra/sites/west"
	const path = "/global-infra/policy-spans/tenant"
	var created atomic.Bool
	var revision atomic.Int64
	m := policySpanTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/global-manager/api/v1"+path, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			if !created.Load() {
				w.WriteHeader(http.StatusNotFound)
				fmt.Fprint(w, `{"error_message":"PolicySpan not found"}`)
				return
			}
			fmt.Fprintf(w, `{"id":"tenant","display_name":"Tenant","path":"%s","_revision":%d,"sites":["%s"]}`, path, revision.Load(), site)
		case http.MethodPut:
			var body struct {
				DisplayName string   `json:"display_name"`
				Revision    *int64   `json:"_revision"`
				Sites       []string `json:"sites"`
			}
			if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&body)) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			assert.Equal(t, "Tenant", body.DisplayName)
			if !created.Swap(true) {
				assert.Nil(t, body.Revision)
				assert.Equal(t, []string{site}, body.Sites)
				revision.Store(1)
				fmt.Fprint(w, `{"id":"tenant","display_name":"Tenant","path":"`+path+`","_revision":1,"sites":["`+site+`"]}`)
				return
			}
			if assert.NotNil(t, body.Revision) {
				assert.Equal(t, revision.Load(), *body.Revision)
			}
			if len(body.Sites) == 1 {
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprint(w, `{"error_message":"site is in use"}`)
				return
			}
			assert.ElementsMatch(t, []string{site, secondSite}, body.Sites)
			revision.Store(2)
			fmt.Fprint(w, `{"id":"tenant","display_name":"Tenant","path":"`+path+`","_revision":2,"sites":["`+secondSite+`","`+site+`"]}`)
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected method %s", r.Method)
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	res := resourceNsxtPolicySpan()
	d := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{
		"nsx_id": "tenant", "display_name": "Tenant", "sites": []interface{}{site},
	})
	require.NoError(t, res.Create(d, m))
	assert.Equal(t, "tenant", d.Id())
	require.NoError(t, res.Read(d, m))
	require.NoError(t, d.Set("sites", []string{site, secondSite}))
	require.NoError(t, res.Update(d, m))
	assert.Equal(t, "tenant", d.Id())
	assert.Equal(t, 2, d.Get("revision"))
	assert.ElementsMatch(t, []interface{}{site, secondSite}, d.Get("sites").(*schema.Set).List())

	require.NoError(t, d.Set("sites", []string{secondSite}))
	require.ErrorContains(t, res.Update(d, m), "site is in use")
	assert.Equal(t, "tenant", d.Id())
	assert.Equal(t, 2, d.Get("revision"))

	d.SetId("/discovered-sites/east/infra/policy-spans/tenant")
	_, err := res.Importer.State(d, m)
	require.ErrorContains(t, err, "invalid PolicySpan import path")
	d.SetId(path)
	_, err = res.Importer.State(d, m)
	require.NoError(t, err)
	assert.Equal(t, "tenant", d.Id())
	require.NoError(t, res.Delete(d, m))
}

func TestUnitNsxt_PolicySpanSystemOwnership(t *testing.T) {
	const path = "/global-infra/policy-spans/default-east"
	m := policySpanTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, "/global-manager/api/v1"+path, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"default-east","display_name":"Default East","path":"`+path+`","_system_owned":true,"sites":["/global-infra/sites/east"]}`)
	})

	res := resourceNsxtPolicySpan()
	d := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{"nsx_id": "default-east"})
	d.SetId(path)
	_, err := res.Importer.State(d, m)
	require.ErrorContains(t, err, "system-owned")
	d.SetId("default-east")
	require.ErrorContains(t, res.Create(d, m), "already exists")
	require.ErrorContains(t, res.Update(d, m), "system-owned")
	require.ErrorContains(t, res.Delete(d, m), "system-owned")

	ds := dataSourceNsxtPolicySpan()
	data := schema.TestResourceDataRaw(t, ds.Schema, map[string]interface{}{"id": "default-east"})
	require.NoError(t, ds.Read(data, m))
	assert.Equal(t, "default-east", data.Id())
	assert.Equal(t, path, data.Get("path"))
	assert.ElementsMatch(t, []interface{}{"/global-infra/sites/east"}, data.Get("sites").(*schema.Set).List())
}

func TestUnitNsxt_PolicySpanAmbiguousName(t *testing.T) {
	m := policySpanTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, "/global-manager/api/v1/global-infra/policy-spans", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("cursor") == "" {
			fmt.Fprint(w, `{"cursor":"next","results":[{"id":"one","display_name":"Tenant"}]}`)
			return
		}
		assert.Equal(t, "next", r.URL.Query().Get("cursor"))
		fmt.Fprint(w, `{"results":[{"id":"two","display_name":"Tenant"}]}`)
	})

	ds := dataSourceNsxtPolicySpan()
	d := schema.TestResourceDataRaw(t, ds.Schema, map[string]interface{}{"display_name": "Tenant"})
	require.ErrorContains(t, ds.Read(d, m), "found multiple PolicySpans")
}
