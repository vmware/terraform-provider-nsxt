// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package nsxt

import (
	"errors"
	"fmt"
	"log"
	"math/big"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/vmware/vsphere-automation-sdk-go/runtime/bindings"
	"github.com/vmware/vsphere-automation-sdk-go/runtime/data"
	"github.com/vmware/vsphere-automation-sdk-go/runtime/protocol/client"
	"github.com/vmware/vsphere-automation-sdk-go/services/nsxt/model"

	utl "github.com/vmware/terraform-provider-nsxt/api/utl"
	"github.com/vmware/terraform-provider-nsxt/nsxt/util"
)

var positiveDecimalPattern = regexp.MustCompile(`^[1-9][0-9]*$`)

func validateAllocationRangeSize(value interface{}, key string) ([]string, []error) {
	const maximum = "1048576"
	count, ok := value.(string)
	if !ok || !positiveDecimalPattern.MatchString(count) ||
		len(count) > len(maximum) || (len(count) == len(maximum) && count > maximum) {
		return nil, []error{fmt.Errorf("%s must be a decimal string between 1 and %s", key, maximum)}
	}
	return nil, nil
}

func validateBlockSubnetSize(value interface{}, key string) ([]string, []error) {
	size, ok := value.(string)
	if ok && len(size) <= 39 && positiveDecimalPattern.MatchString(size) {
		number, valid := new(big.Int).SetString(size, 10)
		if valid && number.BitLen() <= 129 && number.BitLen()-1 == int(number.TrailingZeroBits()) {
			return nil, nil
		}
	}
	return nil, []error{fmt.Errorf("%s must be a positive decimal power of two up to 2^128", key)}
}

func resourceNsxtPolicyIPPoolBlockSubnet() *schema.Resource {
	return &schema.Resource{
		Create: resourceNsxtPolicyIPPoolBlockSubnetCreate,
		Read:   resourceNsxtPolicyIPPoolBlockSubnetRead,
		Update: resourceNsxtPolicyIPPoolBlockSubnetUpdate,
		Delete: resourceNsxtPolicyIPPoolBlockSubnetDelete,
		Importer: &schema.ResourceImporter{
			State: resourceNsxtPolicyIPPoolSubnetImport,
		},

		Schema: map[string]*schema.Schema{
			"nsx_id":       getNsxIDSchema(),
			"path":         getPathSchema(),
			"display_name": getDisplayNameSchema(),
			"description":  getDescriptionSchema(),
			"revision":     getRevisionSchema(),
			"tag":          getTagsSchema(),
			"context":      getContextSchema(false, false, false),
			"auto_assign_gateway": {
				Type:        schema.TypeBool,
				Description: "If true, the first IP in the range will be reserved for gateway",
				Optional:    true,
				Default:     true,
			},
			"size": {
				Type:         schema.TypeInt,
				Description:  "Number of addresses",
				Optional:     true,
				ForceNew:     true,
				Deprecated:   "Use subnet_size on NSX versions that support it.",
				ExactlyOneOf: []string{"size", "subnet_size"},
				ValidateFunc: validatePowerOf2(false, 0),
			},
			"subnet_size": {
				Type:         schema.TypeString,
				Description:  "Total number of addresses in the subnet, as a decimal string",
				Optional:     true,
				ForceNew:     true,
				ExactlyOneOf: []string{"size", "subnet_size"},
				ValidateFunc: validateBlockSubnetSize,
			},
			"allocation_range_size": {
				Type:         schema.TypeString,
				Description:  "Number of addresses available for allocation, as a positive decimal string",
				Optional:     true,
				ValidateFunc: validateAllocationRangeSize,
			},
			"pool_path":  getPolicyPathSchema(true, true, "Policy path to the IP Pool for this Subnet"),
			"block_path": getPolicyPathSchema(true, true, "Policy path to the IP Block"),
		},
	}
}

func resourceNsxtPolicyIPPoolBlockSubnetSchemaToStructValue(d *schema.ResourceData, id string) (*data.StructValue, error) {
	converter := bindings.NewTypeConverter()

	displayName := d.Get("display_name").(string)
	description := d.Get("description").(string)
	blockPath := d.Get("block_path").(string)
	autoAssignGateway := d.Get("auto_assign_gateway").(bool)
	tags := getPolicyTagsFromSchema(d)

	obj := model.IpAddressPoolBlockSubnet{
		DisplayName:       &displayName,
		Description:       &description,
		Tags:              tags,
		AutoAssignGateway: &autoAssignGateway,
		ResourceType:      "IpAddressPoolBlockSubnet",
		IpBlockPath:       &blockPath,
		Id:                &id,
	}
	if size, ok := d.Get("subnet_size").(string); ok && size != "" {
		obj.SubnetSize = &size
	} else if size, ok := d.Get("size").(int); ok && size > 0 {
		size64 := int64(size)
		obj.Size = &size64
	}
	allocationChanged := !d.IsNewResource() && d.HasChange("allocation_range_size")
	if count, ok := d.Get("allocation_range_size").(string); ok && count != "" {
		obj.AllocationRangeSize = &count
	}
	if (obj.SubnetSize != nil || obj.AllocationRangeSize != nil || allocationChanged) &&
		!util.NsxVersionHigherOrEqual("9.2.0") {
		return nil, fmt.Errorf("subnet_size and allocation_range_size require NSX version 9.2.0 or later")
	}

	dataValue, errors := converter.ConvertToVapi(obj, model.IpAddressPoolBlockSubnetBindingType())
	if errors != nil {
		return nil, fmt.Errorf("Error converting Block Subnet: %v", errors[0])
	}

	payload := dataValue.(*data.StructValue)
	if allocationChanged && obj.AllocationRangeSize == nil {
		// The SDK omits empty optional fields. An explicit null clears the range.
		payload.SetField("allocation_range_size", data.NewVoidValue())
	}
	return payload, nil
}

func resourceNsxtPolicyIPPoolBlockSubnetRead(d *schema.ResourceData, m interface{}) error {
	connector := getPolicyConnector(m)
	client := cliIpSubnetsClient(getSessionContext(d, m), connector)
	if client == nil {
		return policyResourceNotSupportedError()
	}
	converter := bindings.NewTypeConverter()

	poolPath := d.Get("pool_path").(string)
	poolID := getPolicyIDFromPath(poolPath)

	id := d.Id()
	if id == "" || poolID == "" {
		return fmt.Errorf("Error obtaining Block Subnet ID")
	}
	subnetID := id
	if strings.Contains(subnetID, "/") {
		subnetID = getPolicyIDFromPath(subnetID)
	}

	backendRead := func() (*model.IpAddressPoolBlockSubnet, error) {
		subnetData, readErr := client.Get(poolID, subnetID)
		if readErr != nil {
			return nil, readErr
		}
		snet, errs := converter.ConvertToGolang(subnetData, model.IpAddressPoolBlockSubnetBindingType())
		if len(errs) > 0 {
			return nil, fmt.Errorf("Error converting Block Subnet %s", errs[0])
		}
		obj := snet.(model.IpAddressPoolBlockSubnet)
		return &obj, nil
	}

	patchFunc := func(patchObj *model.IpAddressPoolBlockSubnet) error {
		// IMPORTANT: patchObj may already include provider-managed tags injected by
		// CacheAwareResourceRead; convert patchObj directly to preserve them.
		sv, convErrs := converter.ConvertToVapi(*patchObj, model.IpAddressPoolBlockSubnetBindingType())
		if convErrs != nil {
			return convErrs[0]
		}
		return client.Patch(poolID, subnetID, sv.(*data.StructValue))
	}

	var blockSubnet *model.IpAddressPoolBlockSubnet
	var err error
	if isCacheEnabledForRead(d, m) {
		key := d.Get("path").(string)
		if key == "" {
			key = id
		}
		blockSubnet, _, _, err = CacheAwareResourceRead[model.IpAddressPoolBlockSubnet](
			d,
			m,
			connector,
			key,
			resourceTypeIpAddressPoolBlockSubnet,
			model.IpAddressPoolBlockSubnetBindingType(),
			backendRead,
			patchFunc,
		)
	} else {
		blockSubnet, err = backendRead()
	}
	if err != nil {
		if isNotFoundError(err) {
			d.SetId("")
			log.Printf("[DEBUG] Block Subnet %s not found", id)
			return nil
		}
		return handleReadError(d, "Block Subnet", id, err)
	}

	d.Set("display_name", blockSubnet.DisplayName)
	d.Set("description", blockSubnet.Description)
	setPolicyTagsInSchema(d, blockSubnet.Tags)
	d.Set("nsx_id", blockSubnet.Id)
	d.Set("path", blockSubnet.Path)
	d.Set("revision", blockSubnet.Revision)
	d.Set("auto_assign_gateway", blockSubnet.AutoAssignGateway)
	_, legacySizeInState := d.GetOk("size")
	_, subnetSizeInState := d.GetOk("subnet_size")
	if subnetSizeInState || (!legacySizeInState && (blockSubnet.Size == nil || *blockSubnet.Size <= 0)) {
		if err := d.Set("subnet_size", blockSubnet.SubnetSize); err != nil {
			return err
		}
	} else if err := d.Set("size", blockSubnet.Size); err != nil {
		return err
	}
	d.Set("pool_path", poolPath)
	d.Set("block_path", blockSubnet.IpBlockPath)
	if err := d.Set("allocation_range_size", blockSubnet.AllocationRangeSize); err != nil {
		return err
	}

	return nil
}

func resourceNsxtPolicyIPPoolBlockSubnetCreate(d *schema.ResourceData, m interface{}) error {
	connector := getPolicyConnector(m)
	client := cliIpSubnetsClient(getSessionContext(d, m), connector)
	if client == nil {
		return policyResourceNotSupportedError()
	}

	poolPath := d.Get("pool_path").(string)
	poolID := getPolicyIDFromPath(poolPath)

	id := d.Get("nsx_id").(string)
	if err := validateNsxID(id); err != nil {
		return err
	}
	if id == "" {
		id = newUUID()
	} else {
		_, err := client.Get(poolID, id)
		if err == nil {
			return fmt.Errorf("Block Subnet with ID '%s' already exists on Pool %s", id, poolID)
		} else if !isNotFoundError(err) {
			return err
		}
	}

	dataValue, err := resourceNsxtPolicyIPPoolBlockSubnetSchemaToStructValue(d, id)
	if err != nil {
		return err
	}

	log.Printf("[INFO] Creating IP Pool Block Subnet with ID %s", id)
	err = client.Patch(poolID, id, dataValue)
	if err != nil {
		return handleCreateError("Block Subnet", id, err)
	}

	d.SetId(id)
	d.Set("nsx_id", id)
	MarkPostWriteAndInvalidateCacheForResourceType(resourceTypeIpAddressPoolBlockSubnet, CacheKeyForResourceID(resourceTypeIpAddressPoolBlockSubnet, d), m)
	return resourceNsxtPolicyIPPoolBlockSubnetRead(d, m)
}

func resourceNsxtPolicyIPPoolBlockSubnetUpdate(d *schema.ResourceData, m interface{}) error {
	connector := getPolicyConnector(m)
	client := cliIpSubnetsClient(getSessionContext(d, m), connector)
	if client == nil {
		return policyResourceNotSupportedError()
	}

	poolPath := d.Get("pool_path").(string)
	poolID := getPolicyIDFromPath(poolPath)

	id := d.Id()
	if id == "" || poolID == "" {
		return fmt.Errorf("Error obtaining Block Subnet ID")
	}

	dataValue, err := resourceNsxtPolicyIPPoolBlockSubnetSchemaToStructValue(d, id)
	if err != nil {
		return err
	}

	log.Printf("[INFO] Creating IP Pool Block Subnet with ID %s", id)
	err = client.Patch(poolID, id, dataValue)
	if err != nil {
		return handleUpdateError("Block Subnet", id, err)
	}
	MarkPostWriteAndInvalidateCacheForResourceType(resourceTypeIpAddressPoolBlockSubnet, CacheKeyForResourceID(resourceTypeIpAddressPoolBlockSubnet, d), m)

	d.SetId(id)
	d.Set("nsx_id", id)
	return resourceNsxtPolicyIPPoolBlockSubnetRead(d, m)
}

func resourceNsxtPolicyIPPoolBlockSubnetDelete(d *schema.ResourceData, m interface{}) error {
	connector := getPolicyConnector(m)
	client := cliIpSubnetsClient(getSessionContext(d, m), connector)
	if client == nil {
		return policyResourceNotSupportedError()
	}

	poolPath := d.Get("pool_path").(string)
	poolID := getPolicyIDFromPath(poolPath)

	id := d.Id()
	if id == "" || poolID == "" {
		return fmt.Errorf("Error obtaining Block Subnet ID")
	}

	log.Printf("[INFO] Deleting Block Subnet with ID %s", id)
	err := client.Delete(poolID, id, nil)
	if err != nil {
		return handleDeleteError("Block Subnet", id, err)
	}
	MarkPostWriteAndInvalidateCacheForResourceType(resourceTypeIpAddressPoolBlockSubnet, CacheKeyForResourceID(resourceTypeIpAddressPoolBlockSubnet, d), m)

	return resourceNsxtPolicyIPPoolBlockSubnetVerifyDelete(getSessionContext(d, m), d, connector)
}

// NOTE: This will not be needed when IPAM is handled by NSXT Policy
func resourceNsxtPolicyIPPoolBlockSubnetVerifyDelete(sessionContext utl.SessionContext, d *schema.ResourceData, connector client.Connector) error {

	client := cliRealizedEntitiesClient(sessionContext, connector)
	if client == nil {
		return policyResourceNotSupportedError()
	}

	path := d.Get("path").(string)
	// Wait for realization state to disappear (not_found) - this means
	// block subnet deletion is realized
	pendingStates := []string{"PENDING"}
	targetStates := []string{"DELETED", "ERROR"}
	stateConf := &resource.StateChangeConf{
		Pending: pendingStates,
		Target:  targetStates,
		Refresh: func() (interface{}, string, error) {

			_, realizationError := client.List(path, nil)
			if realizationError != nil {
				if isNotFoundError(realizationError) {
					return 0, "DELETED", nil
				}
				return 0, "ERROR", realizationError
			}
			// realization info found
			log.Printf("[INFO] IP Block realization still present")
			return 0, "PENDING", nil
		},
		Timeout:    d.Timeout(schema.TimeoutDelete),
		MinTimeout: 1 * time.Second,
		Delay:      1 * time.Second,
	}
	_, err := stateConf.WaitForState()
	if err != nil {
		return fmt.Errorf("Failed to confirm delete realization for %s: %v", path, err)
	}

	return nil
}

func resourceNsxtPolicyIPPoolSubnetImport(d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	importID := d.Id()
	s := strings.Split(importID, "/")
	rd, err := nsxtPolicyPathResourceImporterHelper(d, m)
	if err == nil {
		poolPath, err := getParameterFromPolicyPath("", "/ip-subnets/", importID)
		if err != nil {
			return nil, err
		}
		d.Set("pool_path", poolPath)
		return rd, nil
	} else if !errors.Is(err, ErrNotAPolicyPath) {
		return rd, err
	}
	if len(s) != 2 {
		return nil, fmt.Errorf("Please provide <ip-pool-id>/<subnet-id> as an input")
	}

	poolID := s[0]
	connector := getPolicyConnector(m)
	client := cliIpPoolsClient(getSessionContext(d, m), connector)
	if client == nil {
		return nil, policyResourceNotSupportedError()
	}

	pool, err := client.Get(poolID)
	if err != nil {
		return nil, err
	}
	d.Set("pool_path", pool.Path)

	d.SetId(s[1])

	return []*schema.ResourceData{d}, nil
}
