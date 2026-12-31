//go:build unittest

// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package nsxt

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	vapiErrors "github.com/vmware/vsphere-automation-sdk-go/lib/vapi/std/errors"
	vapiProtocolClient "github.com/vmware/vsphere-automation-sdk-go/runtime/protocol/client"
	nsxModel "github.com/vmware/vsphere-automation-sdk-go/services/nsxt/model"
	"go.uber.org/mock/gomock"

	sharesapi "github.com/vmware/terraform-provider-nsxt/api/infra/shares"
	utl "github.com/vmware/terraform-provider-nsxt/api/utl"
	sharesmocks "github.com/vmware/terraform-provider-nsxt/mocks/infra/shares"
)

var (
	sharedResID           = "sr-001"
	sharedResDisplayName  = "Test Shared Resource"
	sharedResDescription  = "Test shared resource description"
	sharedResRevision     = int64(1)
	sharedResShareID      = "share-1"
	sharedResSharePath    = "/infra/shares/share-1"
	sharedResPath         = "/infra/shares/share-1/resources/sr-001"
	sharedResResourcePath = "/infra/domains/default/groups/group-1"
)

func sharedResAPIResponse() nsxModel.SharedResource {
	return nsxModel.SharedResource{
		Id:              &sharedResID,
		DisplayName:     &sharedResDisplayName,
		Description:     &sharedResDescription,
		Revision:        &sharedResRevision,
		Path:            &sharedResPath,
		ResourceObjects: []nsxModel.ResourceObject{},
	}
}

func minimalSharedResData() map[string]interface{} {
	return map[string]interface{}{
		"display_name": sharedResDisplayName,
		"description":  sharedResDescription,
		"share_path":   sharedResSharePath,
		"resource_object": []interface{}{
			map[string]interface{}{
				"include_children": false,
				"resource_path":    sharedResResourcePath,
			},
		},
	}
}

func setupSharedResMock(t *testing.T, ctrl *gomock.Controller) (*sharesmocks.MockResourcesClient, func()) {
	mockSDK := sharesmocks.NewMockResourcesClient(ctrl)
	mockWrapper := &sharesapi.SharedResourceClientContext{
		Client:     mockSDK,
		ClientType: utl.Local,
	}

	original := cliSharedResourcesClient
	cliSharedResourcesClient = func(_ utl.SessionContext, _ vapiProtocolClient.Connector) *sharesapi.SharedResourceClientContext {
		return mockWrapper
	}

	return mockSDK, func() { cliSharedResourcesClient = original }
}

func TestMockResourceNsxtPolicySharedResourceCreate(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mockSDK, restore := setupSharedResMock(t, ctrl)
	defer restore()

	t.Run("Create success", func(t *testing.T) {
		gomock.InOrder(
			mockSDK.EXPECT().Patch(sharedResShareID, gomock.Any(), gomock.Any(), nil).Return(nil),
			mockSDK.EXPECT().Get(sharedResShareID, gomock.Any()).Return(sharedResAPIResponse(), nil),
		)

		res := resourceNsxtPolicySharedResource()
		d := schema.TestResourceDataRaw(t, res.Schema, minimalSharedResData())

		err := resourceNsxtPolicySharedResourceCreate(d, newGoMockProviderClient())
		require.NoError(t, err)
		assert.NotEmpty(t, d.Id())
	})
}

func TestMockResourceNsxtPolicySharedResourcePermission(t *testing.T) {
	testCases := []struct {
		name       string
		configured string
		returned   string
	}{
		{name: "Legacy backend without permission"},
		{name: "Legacy backend default", returned: "READ_ONLY"},
		{name: "Backend default", returned: "READ_AND_ASSOCIATION"},
		{name: "Read only", configured: "READ_ONLY", returned: "READ_ONLY"},
		{name: "Association only", configured: "ASSOCIATION_ONLY", returned: "ASSOCIATION_ONLY"},
		{name: "Read and association", configured: "READ_AND_ASSOCIATION", returned: "READ_AND_ASSOCIATION"},
	}
	for _, operation := range []string{"create", "update"} {
		for _, testCase := range testCases {
			t.Run(operation+"/"+testCase.name, func(t *testing.T) {
				ctrl := gomock.NewController(t)
				mockSDK, restore := setupSharedResMock(t, ctrl)
				t.Cleanup(restore)

				data := minimalSharedResData()
				if testCase.configured != "" {
					data["with_permission"] = testCase.configured
				}
				res := resourceNsxtPolicySharedResource()
				d := schema.TestResourceDataRaw(t, res.Schema, data)
				response := sharedResAPIResponse()
				if testCase.returned != "" {
					response.WithPermission = &testCase.returned
				}

				gomock.InOrder(
					mockSDK.EXPECT().Patch(sharedResShareID, gomock.Any(), gomock.Any(), nil).DoAndReturn(
						func(_ string, _ string, obj nsxModel.SharedResource, _ *bool) error {
							if testCase.configured == "" {
								assert.Nil(t, obj.WithPermission, "Omitted permissions must use the backend default")
							} else {
								require.NotNil(t, obj.WithPermission)
								assert.Equal(t, testCase.configured, *obj.WithPermission)
							}
							return nil
						},
					),
					mockSDK.EXPECT().Get(sharedResShareID, gomock.Any()).Return(response, nil),
				)

				var err error
				if operation == "create" {
					err = resourceNsxtPolicySharedResourceCreate(d, newGoMockProviderClient())
				} else {
					d.SetId(sharedResID)
					err = resourceNsxtPolicySharedResourceUpdate(d, newGoMockProviderClient())
				}
				require.NoError(t, err)
				assert.Equal(t, testCase.returned, d.Get("with_permission"))
			})
		}
	}
}

func TestUnitNsxt_SharedResourcePermissionValidation(t *testing.T) {
	permissionSchema := resourceNsxtPolicySharedResource().Schema["with_permission"]
	permissions := []string{
		"READ_ONLY",
		"ASSOCIATION_ONLY",
		"READ_AND_ASSOCIATION",
		"INVALID",
		"association_only",
	}
	for _, permission := range permissions {
		t.Run(permission, func(t *testing.T) {
			_, errors := permissionSchema.ValidateFunc(permission, "with_permission")
			if permission == "INVALID" || permission == "association_only" {
				require.NotEmpty(t, errors)
			} else {
				require.Empty(t, errors)
			}
		})
	}
}

func TestMockResourceNsxtPolicySharedResourceRead(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mockSDK, restore := setupSharedResMock(t, ctrl)
	defer restore()

	t.Run("Read success", func(t *testing.T) {
		mockSDK.EXPECT().Get(sharedResShareID, sharedResID).Return(sharedResAPIResponse(), nil)

		res := resourceNsxtPolicySharedResource()
		d := schema.TestResourceDataRaw(t, res.Schema, minimalSharedResData())
		d.SetId(sharedResID)

		err := resourceNsxtPolicySharedResourceRead(d, newGoMockProviderClient())
		require.NoError(t, err)
		assert.Equal(t, sharedResDisplayName, d.Get("display_name"))
	})

	t.Run("Read not found clears ID", func(t *testing.T) {
		mockSDK.EXPECT().Get(sharedResShareID, sharedResID).Return(nsxModel.SharedResource{}, vapiErrors.NotFound{})

		res := resourceNsxtPolicySharedResource()
		d := schema.TestResourceDataRaw(t, res.Schema, minimalSharedResData())
		d.SetId(sharedResID)

		err := resourceNsxtPolicySharedResourceRead(d, newGoMockProviderClient())
		require.NoError(t, err)
		assert.Empty(t, d.Id())
	})

	t.Run("Read fails when ID is empty", func(t *testing.T) {
		res := resourceNsxtPolicySharedResource()
		d := schema.TestResourceDataRaw(t, res.Schema, minimalSharedResData())

		err := resourceNsxtPolicySharedResourceRead(d, newGoMockProviderClient())
		require.Error(t, err)
	})

	t.Run("Read clears missing permission", func(t *testing.T) {
		mockSDK.EXPECT().Get(sharedResShareID, sharedResID).Return(sharedResAPIResponse(), nil)
		data := minimalSharedResData()
		data["with_permission"] = "ASSOCIATION_ONLY"
		d := schema.TestResourceDataRaw(t, resourceNsxtPolicySharedResource().Schema, data)
		d.SetId(sharedResID)

		err := resourceNsxtPolicySharedResourceRead(d, newGoMockProviderClient())
		require.NoError(t, err)
		assert.Empty(t, d.Get("with_permission"))
	})
}

func TestMockResourceNsxtPolicySharedResourceUpdate(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mockSDK, restore := setupSharedResMock(t, ctrl)
	defer restore()

	t.Run("Update success", func(t *testing.T) {
		gomock.InOrder(
			mockSDK.EXPECT().Patch(sharedResShareID, sharedResID, gomock.Any(), nil).Return(nil),
			mockSDK.EXPECT().Get(sharedResShareID, sharedResID).Return(sharedResAPIResponse(), nil),
		)

		res := resourceNsxtPolicySharedResource()
		d := schema.TestResourceDataRaw(t, res.Schema, minimalSharedResData())
		d.SetId(sharedResID)

		err := resourceNsxtPolicySharedResourceUpdate(d, newGoMockProviderClient())
		require.NoError(t, err)
	})

	t.Run("Update preserves permission learned from Read", func(t *testing.T) {
		permission := "ASSOCIATION_ONLY"
		response := sharedResAPIResponse()
		response.WithPermission = &permission
		d := schema.TestResourceDataRaw(t, resourceNsxtPolicySharedResource().Schema, minimalSharedResData())
		d.SetId(sharedResID)
		gomock.InOrder(
			mockSDK.EXPECT().Get(sharedResShareID, sharedResID).Return(response, nil),
			mockSDK.EXPECT().Patch(sharedResShareID, sharedResID, gomock.Any(), nil).DoAndReturn(
				func(_ string, _ string, obj nsxModel.SharedResource, _ *bool) error {
					require.NotNil(t, obj.WithPermission)
					assert.Equal(t, permission, *obj.WithPermission)
					return nil
				},
			),
			mockSDK.EXPECT().Get(sharedResShareID, sharedResID).Return(response, nil),
		)
		require.NoError(t, resourceNsxtPolicySharedResourceRead(d, newGoMockProviderClient()))
		require.NoError(t, d.Set("display_name", "Updated shared resource"))
		require.NoError(t, resourceNsxtPolicySharedResourceUpdate(d, newGoMockProviderClient()))
	})
}

func TestMockResourceNsxtPolicySharedResourceDelete(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mockSDK, restore := setupSharedResMock(t, ctrl)
	defer restore()

	t.Run("Delete success", func(t *testing.T) {
		mockSDK.EXPECT().Delete(sharedResShareID, sharedResID, nil).Return(nil)

		res := resourceNsxtPolicySharedResource()
		d := schema.TestResourceDataRaw(t, res.Schema, minimalSharedResData())
		d.SetId(sharedResID)

		err := resourceNsxtPolicySharedResourceDelete(d, newGoMockProviderClient())
		require.NoError(t, err)
	})

	t.Run("Delete fails when ID is empty", func(t *testing.T) {
		res := resourceNsxtPolicySharedResource()
		d := schema.TestResourceDataRaw(t, res.Schema, minimalSharedResData())

		err := resourceNsxtPolicySharedResourceDelete(d, newGoMockProviderClient())
		require.Error(t, err)
	})
}

func TestUnitNsxt_resourceNsxtPolicySharedResourceImporter(t *testing.T) {
	res := resourceNsxtPolicySharedResource()

	t.Run("valid path sets share_path", func(t *testing.T) {
		d := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{})
		d.SetId(sharedResPath)

		out, err := resourceNsxtPolicySharedResourceImporter(d, newGoMockProviderClient())
		require.NoError(t, err)
		require.Len(t, out, 1)
		assert.Equal(t, sharedResID, d.Id())
		assert.Equal(t, sharedResSharePath, d.Get("share_path"))
	})

	t.Run("non-policy-path id fails", func(t *testing.T) {
		d := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{})
		d.SetId("plain-id")

		_, err := resourceNsxtPolicySharedResourceImporter(d, newGoMockProviderClient())
		require.Error(t, err)
	})

	t.Run("Import and Read populate permission", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockSDK, restore := setupSharedResMock(t, ctrl)
		t.Cleanup(restore)
		permission := "ASSOCIATION_ONLY"
		response := sharedResAPIResponse()
		response.WithPermission = &permission
		mockSDK.EXPECT().Get(sharedResShareID, sharedResID).Return(response, nil)
		d := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{})
		d.SetId(sharedResPath)

		_, err := resourceNsxtPolicySharedResourceImporter(d, newGoMockProviderClient())
		require.NoError(t, err)
		require.NoError(t, resourceNsxtPolicySharedResourceRead(d, newGoMockProviderClient()))
		assert.Equal(t, permission, d.Get("with_permission"))
	})
}
