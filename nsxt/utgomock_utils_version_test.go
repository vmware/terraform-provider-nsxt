//go:build unittest

// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

// To generate the mock for this test, run:
// mockgen -destination=mocks/nsx/node/VersionClient.go -package=mocks -source=<local path>/vsphere-automation-sdk-go/services/nsxt-mp/nsx/node/VersionClient.go VersionClient

package nsxt

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	vapiErrors "github.com/vmware/vsphere-automation-sdk-go/lib/vapi/std/errors"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	vapiProtocolClient "github.com/vmware/vsphere-automation-sdk-go/runtime/protocol/client"
	nsxModel "github.com/vmware/vsphere-automation-sdk-go/services/nsxt-mp/nsx/model"
	"go.uber.org/mock/gomock"

	nodeAPI "github.com/vmware/terraform-provider-nsxt/api/nsx/node"
	utl "github.com/vmware/terraform-provider-nsxt/api/utl"
	nodemocks "github.com/vmware/terraform-provider-nsxt/mocks/nsx/node"
)

func setupVersionMock(ctrl *gomock.Controller) (*nodemocks.MockVersionClient, func()) {
	mockSDK := nodemocks.NewMockVersionClient(ctrl)
	mockWrapper := &nodeAPI.NodeVersionClientContext{
		Client:     mockSDK,
		ClientType: utl.Local,
	}
	original := cliVersionClient
	cliVersionClient = func(_ utl.SessionContext, _ vapiProtocolClient.Connector) *nodeAPI.NodeVersionClientContext {
		return mockWrapper
	}
	return mockSDK, func() { cliVersionClient = original }
}

func TestMockNsxtGetNSXVersion(t *testing.T) {
	t.Run("prefers ProductVersion when present", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mockSDK, restore := setupVersionMock(ctrl)
		defer restore()

		nodeVersion := "4.1.0.0.0"
		productVersion := "4.1.0"
		mockSDK.EXPECT().Get().Return(nsxModel.NodeVersion{NodeVersion: &nodeVersion, ProductVersion: &productVersion}, nil)

		version, err := getNSXVersion(nil)
		require.NoError(t, err)
		assert.Equal(t, "4.1.0", version)
	})

	t.Run("falls back to NodeVersion when ProductVersion is absent", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mockSDK, restore := setupVersionMock(ctrl)
		defer restore()

		nodeVersion := "4.1.0.0.0"
		mockSDK.EXPECT().Get().Return(nsxModel.NodeVersion{NodeVersion: &nodeVersion}, nil)

		version, err := getNSXVersion(nil)
		require.NoError(t, err)
		assert.Equal(t, "4.1.0.0.0", version)
	})

	t.Run("Get error is propagated", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mockSDK, restore := setupVersionMock(ctrl)
		defer restore()

		mockSDK.EXPECT().Get().Return(nsxModel.NodeVersion{}, errors.New("connection error"))

		_, err := getNSXVersion(nil)
		require.Error(t, err)
	})
}

func TestMockNsxtInitNSXVersion(t *testing.T) {
	t.Run("success sets util.NsxVersion", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mockSDK, restore := setupVersionMock(ctrl)
		defer restore()

		nodeVersion := "4.1.0.0.0"
		productVersion := "4.1.0"
		mockSDK.EXPECT().Get().Return(nsxModel.NodeVersion{NodeVersion: &nodeVersion, ProductVersion: &productVersion}, nil)

		err := initNSXVersion(nil)
		require.NoError(t, err)
	})

	t.Run("error is propagated", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mockSDK, restore := setupVersionMock(ctrl)
		defer restore()

		mockSDK.EXPECT().Get().Return(nsxModel.NodeVersion{}, errors.New("connection error"))

		err := initNSXVersion(nil)
		require.Error(t, err)
	})
}

func TestMockNsxtVersionDiscoveryFallback(t *testing.T) {
	for _, tc := range []struct {
		name     string
		nodeErr  error
		body     string
		status   int
		want     string
		wantErr  string
		fallback bool
	}{
		{"site version", vapiErrors.NotFound{}, `{"site_version":"9.2","compatibility_list":["9.1","9.2"]}`, 200, "9.2.0", "", true},
		{"missing site version", vapiErrors.NotFound{}, `{}`, 200, "", "no site_version", true},
		{"invalid site version", vapiErrors.NotFound{}, `{"site_version":"invalid"}`, 200, "", "invalid NSX site", true},
		{"site API failure", vapiErrors.NotFound{}, `{"error_message":"denied"}`, 403, "", "site compatibility version", true},
		{"node authentication failure", vapiErrors.Unauthorized{}, "", 200, "", "Failed to retrieve NSX version", false},
		{"node transport failure", errors.New("connection error"), "", 200, "", "connection error", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockSDK, restore := setupVersionMock(ctrl)
			t.Cleanup(restore)
			mockSDK.EXPECT().Get().Return(nsxModel.NodeVersion{}, tc.nodeErr)
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				assert.Equal(t, "/api/v1/sites/compatibility", r.URL.Path)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			connector := vapiProtocolClient.NewConnector(server.URL, vapiProtocolClient.UsingRest(nil))
			got, err := getNSXVersion(connector)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tc.want, got)
			}
			if tc.fallback {
				assert.Equal(t, 1, calls)
			} else {
				assert.Zero(t, calls)
			}
		})
	}
}
