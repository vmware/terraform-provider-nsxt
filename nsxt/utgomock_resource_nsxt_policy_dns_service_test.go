//go:build unittest

// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package nsxt

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	vapiErrors "github.com/vmware/vsphere-automation-sdk-go/lib/vapi/std/errors"
	vapiProtocolClient "github.com/vmware/vsphere-automation-sdk-go/runtime/protocol/client"
	nsxModel "github.com/vmware/vsphere-automation-sdk-go/services/nsxt/model"
	"go.uber.org/mock/gomock"

	apiprojects "github.com/vmware/terraform-provider-nsxt/api/orgs/projects"
	utl "github.com/vmware/terraform-provider-nsxt/api/utl"
	projectmocks "github.com/vmware/terraform-provider-nsxt/mocks/orgs/projects"
	"github.com/vmware/terraform-provider-nsxt/nsxt/util"
)

var (
	dnsSvcID          = "dns-service-id"
	dnsSvcDisplayName = "test-dns-service"
	dnsSvcDescription = "Test Policy DNS Service"
	dnsSvcRevision    = int64(1)
)

func dnsSvcAPIResponse() nsxModel.DnsService {
	listenerIP := "/orgs/default/projects/p1/ip-address-allocations/ip1"
	tgw := "/orgs/default/projects/p1/transit-gateways/tgw1"
	return nsxModel.DnsService{
		Id:                 &dnsSvcID,
		DisplayName:        &dnsSvcDisplayName,
		Description:        &dnsSvcDescription,
		Revision:           &dnsSvcRevision,
		ServiceAttachments: []nsxModel.DnsServiceAttachment{{AllocatedIps: []string{listenerIP}, TransitGateway: &tgw}},
	}
}

func minimalDnsSvcData() map[string]interface{} {
	return map[string]interface{}{
		"display_name": dnsSvcDisplayName,
		"description":  dnsSvcDescription,
		"nsx_id":       dnsSvcID,
		"service_attachments": []interface{}{map[string]interface{}{
			"allocated_ips":   []interface{}{"/orgs/default/projects/p1/ip-address-allocations/ip1"},
			"transit_gateway": "/orgs/default/projects/p1/transit-gateways/tgw1",
		}},
	}
}

func setupDnsSvcMock(t *testing.T, ctrl *gomock.Controller) (*projectmocks.MockDnsServicesClient, func()) {
	mockSDK := projectmocks.NewMockDnsServicesClient(ctrl)
	mockWrapper := &apiprojects.DnsServiceClientContext{
		Client:     mockSDK,
		ClientType: utl.Multitenancy,
		ProjectID:  "project1",
	}

	original := cliPolicyDnsServicesClient
	cliPolicyDnsServicesClient = func(_ utl.SessionContext, _ vapiProtocolClient.Connector) *apiprojects.DnsServiceClientContext {
		return mockWrapper
	}
	return mockSDK, func() { cliPolicyDnsServicesClient = original }
}

func TestMockResourceNsxtPolicyDnsServiceCreate(t *testing.T) {
	t.Run("Create success", func(t *testing.T) {
		util.NsxVersion = "9.2.0"
		defer func() { util.NsxVersion = "" }()

		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mockSDK, restore := setupDnsSvcMock(t, ctrl)
		defer restore()

		notFoundErr := vapiErrors.NotFound{}
		gomock.InOrder(
			mockSDK.EXPECT().Get(gomock.Any(), gomock.Any(), dnsSvcID).Return(nsxModel.DnsService{}, notFoundErr),
			mockSDK.EXPECT().Patch(gomock.Any(), gomock.Any(), dnsSvcID, gomock.Any()).Return(nil),
			mockSDK.EXPECT().Get(gomock.Any(), gomock.Any(), dnsSvcID).Return(dnsSvcAPIResponse(), nil),
		)

		res := resourceNsxtPolicyDnsService()
		assert.Equal(t, schema.TypeSet, res.Schema["service_attachments"].Elem.(*schema.Resource).Schema["allocated_ips"].Type)
		d := schema.TestResourceDataRaw(t, res.Schema, minimalDnsSvcData())

		err := resourceNsxtPolicyDnsServiceCreate(d, newGoMockProviderClient())
		require.NoError(t, err)
		assert.Equal(t, dnsSvcID, d.Id())
	})

	t.Run("Create success with dual stack allocated_ips", func(t *testing.T) {
		util.NsxVersion = "9.2.0"
		defer func() { util.NsxVersion = "" }()

		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mockSDK, restore := setupDnsSvcMock(t, ctrl)
		defer restore()

		dualData := minimalDnsSvcData()
		dualData["service_attachments"].([]interface{})[0].(map[string]interface{})["allocated_ips"] = []interface{}{
			"/orgs/default/projects/p1/ip-address-allocations/v4",
			"/orgs/default/projects/p1/ip-address-allocations/v6",
		}

		notFoundErr := vapiErrors.NotFound{}
		var capturedObj nsxModel.DnsService
		gomock.InOrder(
			mockSDK.EXPECT().Get(gomock.Any(), gomock.Any(), dnsSvcID).Return(nsxModel.DnsService{}, notFoundErr),
			mockSDK.EXPECT().Patch(gomock.Any(), gomock.Any(), dnsSvcID, gomock.Any()).DoAndReturn(
				func(_ string, _ string, _ string, obj nsxModel.DnsService) error {
					capturedObj = obj
					return nil
				}),
			mockSDK.EXPECT().Get(gomock.Any(), gomock.Any(), dnsSvcID).Return(dnsSvcAPIResponse(), nil),
		)

		res := resourceNsxtPolicyDnsService()
		assert.Equal(t, schema.TypeSet, res.Schema["service_attachments"].Elem.(*schema.Resource).Schema["allocated_ips"].Type)

		d := schema.TestResourceDataRaw(t, res.Schema, dualData)

		err := resourceNsxtPolicyDnsServiceCreate(d, newGoMockProviderClient())
		require.NoError(t, err)
		assert.Equal(t, dnsSvcID, d.Id())
		assert.ElementsMatch(t, []string{
			"/orgs/default/projects/p1/ip-address-allocations/v4",
			"/orgs/default/projects/p1/ip-address-allocations/v6",
		}, capturedObj.ServiceAttachments[0].AllocatedIps)
	})

	t.Run("Create fails on old NSX version", func(t *testing.T) {
		util.NsxVersion = "9.1.0"
		defer func() { util.NsxVersion = "" }()

		res := resourceNsxtPolicyDnsService()
		d := schema.TestResourceDataRaw(t, res.Schema, minimalDnsSvcData())

		err := resourceNsxtPolicyDnsServiceCreate(d, newGoMockProviderClient())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "9.2.0")
	})
}

func TestMockResourceNsxtPolicyDnsServiceRead(t *testing.T) {
	t.Run("Read success", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mockSDK, restore := setupDnsSvcMock(t, ctrl)
		defer restore()

		mockSDK.EXPECT().Get(gomock.Any(), gomock.Any(), dnsSvcID).Return(dnsSvcAPIResponse(), nil)

		res := resourceNsxtPolicyDnsService()
		d := schema.TestResourceDataRaw(t, res.Schema, minimalDnsSvcData())
		d.SetId(dnsSvcID)

		err := resourceNsxtPolicyDnsServiceRead(d, newGoMockProviderClient())
		require.NoError(t, err)
		assert.Equal(t, dnsSvcDisplayName, d.Get("display_name"))
	})

	t.Run("Read success with dual stack allocated_ips", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mockSDK, restore := setupDnsSvcMock(t, ctrl)
		defer restore()

		apiResp := dnsSvcAPIResponse()
		apiResp.ServiceAttachments[0].AllocatedIps = []string{
			"/orgs/default/projects/p1/ip-address-allocations/v4",
			"/orgs/default/projects/p1/ip-address-allocations/v6",
		}
		mockSDK.EXPECT().Get(gomock.Any(), gomock.Any(), dnsSvcID).Return(apiResp, nil)

		res := resourceNsxtPolicyDnsService()
		d := schema.TestResourceDataRaw(t, res.Schema, minimalDnsSvcData())
		d.SetId(dnsSvcID)

		err := resourceNsxtPolicyDnsServiceRead(d, newGoMockProviderClient())
		require.NoError(t, err)
		assert.Equal(t, dnsSvcDisplayName, d.Get("display_name"))
		listenerSet := d.Get("service_attachments.0.allocated_ips").(*schema.Set)
		assert.Equal(t, 2, listenerSet.Len())
		assert.True(t, listenerSet.Contains("/orgs/default/projects/p1/ip-address-allocations/v4"))
		assert.True(t, listenerSet.Contains("/orgs/default/projects/p1/ip-address-allocations/v6"))
	})

	t.Run("Read rejects missing attachment without clearing state", func(t *testing.T) {
		mockSDK, restore := setupDnsSvcMock(t, gomock.NewController(t))
		defer restore()
		mockSDK.EXPECT().Get(gomock.Any(), gomock.Any(), dnsSvcID).Return(nsxModel.DnsService{}, nil)
		d := schema.TestResourceDataRaw(t, resourceNsxtPolicyDnsService().Schema, minimalDnsSvcData())
		d.SetId(dnsSvcID)
		err := resourceNsxtPolicyDnsServiceRead(d, newGoMockProviderClient())
		require.ErrorContains(t, err, "exactly one attachment")
		assert.Equal(t, dnsSvcID, d.Id())
		assert.Equal(t, *dnsSvcAPIResponse().ServiceAttachments[0].TransitGateway, d.Get("service_attachments.0.transit_gateway"))
	})

	t.Run("Read not found clears ID", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mockSDK, restore := setupDnsSvcMock(t, ctrl)
		defer restore()

		mockSDK.EXPECT().Get(gomock.Any(), gomock.Any(), dnsSvcID).Return(nsxModel.DnsService{}, vapiErrors.NotFound{})

		res := resourceNsxtPolicyDnsService()
		d := schema.TestResourceDataRaw(t, res.Schema, minimalDnsSvcData())
		d.SetId(dnsSvcID)

		err := resourceNsxtPolicyDnsServiceRead(d, newGoMockProviderClient())
		require.NoError(t, err)
		assert.Empty(t, d.Id())
	})
}

func TestMockResourceNsxtPolicyDnsServiceUpdate(t *testing.T) {
	t.Run("Update success", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mockSDK, restore := setupDnsSvcMock(t, ctrl)
		defer restore()

		gomock.InOrder(
			mockSDK.EXPECT().Update(gomock.Any(), gomock.Any(), dnsSvcID, gomock.Any()).Return(dnsSvcAPIResponse(), nil),
			mockSDK.EXPECT().Get(gomock.Any(), gomock.Any(), dnsSvcID).Return(dnsSvcAPIResponse(), nil),
		)

		res := resourceNsxtPolicyDnsService()
		d := schema.TestResourceDataRaw(t, res.Schema, minimalDnsSvcData())
		d.SetId(dnsSvcID)

		err := resourceNsxtPolicyDnsServiceUpdate(d, newGoMockProviderClient())
		require.NoError(t, err)
	})
}

func TestMockResourceNsxtPolicyDnsServiceDelete(t *testing.T) {
	t.Run("Delete success", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mockSDK, restore := setupDnsSvcMock(t, ctrl)
		defer restore()

		mockSDK.EXPECT().Delete(gomock.Any(), gomock.Any(), dnsSvcID).Return(nil)

		res := resourceNsxtPolicyDnsService()
		d := schema.TestResourceDataRaw(t, res.Schema, minimalDnsSvcData())
		d.SetId(dnsSvcID)

		err := resourceNsxtPolicyDnsServiceDelete(d, newGoMockProviderClient())
		require.NoError(t, err)
	})
}

func TestUnitNsxt_DnsForwarderSchemaRoundTrip(t *testing.T) {
	raw := minimalDnsSvcData()
	raw["forwarder_config"] = []interface{}{map[string]interface{}{"cache_size": 2048, "upstream_servers": []interface{}{"192.0.2.1", "192.0.2.2"}, "shared_zone_forwarding_mode": "FORWARD_ONLY"}}
	res := resourceNsxtPolicyDnsService()
	d := schema.TestResourceDataRaw(t, res.Schema, raw)
	obj := policyDnsServiceFromSchema(d)
	require.NotNil(t, obj.ForwarderConfig)
	assert.Equal(t, int64(2048), *obj.ForwarderConfig.CacheSize)
	assert.Equal(t, []string{"192.0.2.1", "192.0.2.2"}, obj.ForwarderConfig.UpstreamServers)
	assert.Equal(t, "FORWARD_ONLY", *obj.ForwarderConfig.SharedZoneForwardingMode)
	dest := schema.TestResourceDataRaw(t, res.Schema, nil)
	require.NoError(t, policyDnsServiceToSchema(dest, obj))
	assert.Equal(t, d.Get("forwarder_config"), dest.Get("forwarder_config"))
	require.NoError(t, policyDnsServiceToSchema(dest, dnsSvcAPIResponse()))
	assert.Empty(t, dest.Get("forwarder_config"))
}

func TestDnsServiceAttachmentWireFormat(t *testing.T) {
	obj := dnsSvcAPIResponse()
	obj.ServiceAttachments[0].AllocatedIps = append(obj.ServiceAttachments[0].AllocatedIps, "/orgs/default/projects/p1/ip-address-allocations/ip2")
	attachment := map[string]interface{}{
		"transit_gateway": *obj.ServiceAttachments[0].TransitGateway,
		"allocated_ips":   obj.ServiceAttachments[0].AllocatedIps,
	}
	m, closeServer := newVapiRestTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet {
			var body map[string]json.RawMessage
			if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&body)) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			expected, err := json.Marshal([]interface{}{attachment})
			assert.NoError(t, err)
			assert.JSONEq(t, string(expected), string(body["service_attachments"]))
			assert.NotContains(t, body, "allocated_listener_ips")
			assert.NotContains(t, body, "transit_gateway")
		}
		if r.Method == http.MethodPatch {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"service_attachments": []interface{}{attachment}})
	})
	defer closeServer()
	connector := vapiProtocolClient.NewConnector(m.Host, vapiProtocolClient.UsingRest(nil), vapiProtocolClient.WithHttpClient(m.PolicyHTTPClient))
	c := cliPolicyDnsServicesClient(utl.SessionContext{ClientType: utl.Multitenancy}, connector)
	require.NoError(t, c.Patch("default", "p1", dnsSvcID, obj))
	updated, err := c.Update("default", "p1", dnsSvcID, obj)
	require.NoError(t, err)
	require.Len(t, updated.ServiceAttachments, 1)
	assert.Equal(t, obj.ServiceAttachments[0].TransitGateway, updated.ServiceAttachments[0].TransitGateway)
	assert.ElementsMatch(t, obj.ServiceAttachments[0].AllocatedIps, updated.ServiceAttachments[0].AllocatedIps)
	got, err := c.Get("default", "p1", dnsSvcID)
	require.NoError(t, err)
	require.Len(t, got.ServiceAttachments, 1)
	assert.Equal(t, obj.ServiceAttachments[0].TransitGateway, got.ServiceAttachments[0].TransitGateway)
	assert.ElementsMatch(t, obj.ServiceAttachments[0].AllocatedIps, got.ServiceAttachments[0].AllocatedIps)
}
