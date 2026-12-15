// Package test provides a minimal in-process fake of the nulink API for
// local development against the fco-apiserver. It serves the VM endpoints
// with canned data; mutation endpoints return a generic request response
// and /validate endpoints always succeed.
package test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/fi-ts/nulink-go/client"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"
)

// Start boots the fake nulink API and returns the generated client dialed
// at it, the server URL and a cleanup func that stops the server.
func Start() (*client.Client, string, func(), error) {
	mux := http.NewServeMux()
	registerVMHandlers(mux)
	registerContainerHandlers(mux)

	// Enable h2c so gRPC-over-HTTP clients work against the fake.
	protocols := &http.Protocols{}
	protocols.SetHTTP1(true)
	protocols.SetHTTP2(true)
	protocols.SetUnencryptedHTTP2(true)

	server := httptest.NewUnstartedServer(mux)
	server.Config.Protocols = protocols
	server.Start()

	c, err := client.NewClient(server.URL)
	if err != nil {
		server.Close()
		return nil, "", func() {}, fmt.Errorf("create nulink client: %w", err)
	}

	return c, server.URL, server.Close, nil
}

func registerVMHandlers(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/mvm/location", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, defaultLocations())
	})

	mux.HandleFunc("GET /api/v1/mvm/datacenter", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, defaultDatacenters())
	})

	mux.HandleFunc("GET /api/v1/mvm/os", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, defaultOSs())
	})

	mux.HandleFunc("GET /api/v1/mvm/stagetype", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, defaultStageTypes())
	})

	mux.HandleFunc("GET /api/v1/mvm/vlan", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		datacenterUUID := query.Get("datacenter_uuid")
		domainUUID := query.Get("domain_uuid")
		all := defaultVlans()
		if datacenterUUID == "" && domainUUID == "" {
			writeJSON(w, all)
			return
		}
		filtered := &client.VMInstanceGetVlansResponseModel{}
		for _, vlan := range all.Vlans {
			if datacenterUUID != "" && vlan.DatacenterUuid.String() != datacenterUUID {
				continue
			}
			if domainUUID != "" && (vlan.DomainUuid == nil || vlan.DomainUuid.String() != domainUUID) {
				continue
			}
			filtered.Vlans = append(filtered.Vlans, vlan)
		}
		writeJSON(w, filtered)
	})

	mux.HandleFunc("GET /api/v1/tenant/ldap", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, defaultLDAPs())
	})

	mux.HandleFunc("GET /api/v1/tenant/contact", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, defaultContacts())
	})

	mux.HandleFunc("POST /api/v1/tenant/contact", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, genericResponse("create_contact", entity(client.Contact, client.Create, createdContactUUID)))
	})
	mux.HandleFunc("POST /api/v1/tenant/contact/create/validate", validateOK)

	mux.HandleFunc("PUT /api/v1/tenant/contact/{contact_uuid}/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, genericResponse("update_contact", entity(client.Contact, client.Update, r.PathValue("contact_uuid"))))
	})
	mux.HandleFunc("POST /api/v1/tenant/contact/{contact_uuid}/update/validate", validateOK)

	mux.HandleFunc("GET /api/v1/tenant/domain", func(w http.ResponseWriter, r *http.Request) {
		datacenterUUID := r.URL.Query().Get("datacenter_uuid")
		all := defaultDomains()
		if datacenterUUID == "" {
			writeJSON(w, all)
			return
		}
		filtered := &client.TenantGetDomainsResponseModel{}
		for _, domain := range all.Domains {
			if domain.Datacenters == nil {
				continue
			}
			for _, datacenter := range *domain.Datacenters {
				if datacenter.DatacenterUuid.String() == datacenterUUID {
					filtered.Domains = append(filtered.Domains, domain)
					break
				}
			}
		}
		writeJSON(w, filtered)
	})

	// Optional instance_uuid and project_uuid queries narrow the result;
	// an unknown instance_uuid gets a 404.
	mux.HandleFunc("GET /api/v1/mvm/instance", func(w http.ResponseWriter, r *http.Request) {
		instanceUUID := r.URL.Query().Get("instance_uuid")
		projectUUID := r.URL.Query().Get("project_uuid")

		out := &client.VMInstanceGetVMsResponseModel{}
		for _, item := range defaultVMs().Instances {
			// Try Windows first: the union helpers unmarshal any record into
			// either struct; domain_uuid marks windows records.
			var vmUUID, vmProject string
			if win, err := item.AsNucleusDBWindowsVMs(); err == nil && win.DomainUuid != nil {
				vmUUID, vmProject = win.VmUuid.String(), win.ProjectUuid.String()
			} else if lin, err := item.AsNucleusDBLinuxVMs(); err == nil {
				vmUUID, vmProject = lin.VmUuid.String(), lin.ProjectUuid.String()
			} else {
				continue
			}
			if instanceUUID != "" && vmUUID != instanceUUID {
				continue
			}
			if projectUUID != "" && vmProject != projectUUID {
				continue
			}
			out.Instances = append(out.Instances, item)
		}
		if instanceUUID != "" && len(out.Instances) == 0 {
			http.Error(w, "vm instance not found", http.StatusNotFound)
			return
		}
		writeJSON(w, out)
	})

	mux.HandleFunc("POST /api/v1/mvm/instance/linux", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, genericResponse("create_vm_application_server", entity(client.Vm, client.Create, linuxVMUUID)))
	})
	mux.HandleFunc("POST /api/v1/mvm/instance/linux/create/validate", validateOK)

	mux.HandleFunc("POST /api/v1/mvm/instance/windows", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, genericResponse("create_vm_application_server", entity(client.Vm, client.Create, windowsVMUUID)))
	})
	mux.HandleFunc("POST /api/v1/mvm/instance/windows/create/validate", validateOK)

	mux.HandleFunc("DELETE /api/v1/mvm/instance/{instance_uuid}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, genericResponse("delete_vm", entity(client.Vm, client.Delete, r.PathValue("instance_uuid"))))
	})

	// Add disks: one created disk entity per requested disk.
	mux.HandleFunc("POST /api/v1/mvm/instance/linux/{instance_uuid}/disks", func(w http.ResponseWriter, r *http.Request) {
		var body client.VMInstanceAddDiskLinuxInputModel
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		writeJSON(w, createdDisksResponse(len(body.Disks)))
	})
	mux.HandleFunc("POST /api/v1/mvm/instance/linux/{instance_uuid}/disks/create/validate", validateOK)

	mux.HandleFunc("POST /api/v1/mvm/instance/windows/{instance_uuid}/disks", func(w http.ResponseWriter, r *http.Request) {
		var body client.VMInstanceAddDiskWindowsInputModel
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		writeJSON(w, createdDisksResponse(len(body.Disks)))
	})
	mux.HandleFunc("POST /api/v1/mvm/instance/windows/{instance_uuid}/disks/create/validate", validateOK)

	mux.HandleFunc("PUT /api/v1/mvm/instance/{instance_uuid}/disk/{disk_uuid}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, genericResponse("update_vm_update_disk", entity(client.Disk, client.Update, r.PathValue("disk_uuid"))))
	})
	mux.HandleFunc("POST /api/v1/mvm/instance/{instance_uuid}/disk/{disk_uuid}/update/validate", validateOK)

	mux.HandleFunc("DELETE /api/v1/mvm/instance/{instance_uuid}/disk/{disk_uuid}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, genericResponse("update_vm_delete_disk", entity(client.Disk, client.Delete, r.PathValue("disk_uuid"))))
	})

	mux.HandleFunc("POST /api/v1/mvm/instance/{instance_uuid}/ip", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, genericResponse("update_vm_create_ip", entity(client.Ip, client.Create, createdInterfaceUUID)))
	})

	// Move an IP address to another VM.
	mux.HandleFunc("PUT /api/v1/mvm/instance/{instance_uuid}/ip/{interface_uuid}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, genericResponse("update_vm_update_ip", entity(client.Ip, client.Update, r.PathValue("interface_uuid"))))
	})

	mux.HandleFunc("DELETE /api/v1/mvm/instance/{instance_uuid}/ip/{interface_uuid}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, genericResponse("update_vm_delete_ip", entity(client.Ip, client.Delete, r.PathValue("interface_uuid"))))
	})

	// Update: contact, labels and performance class (cpu/ram).
	mux.HandleFunc("PUT /api/v1/mvm/instance/{instance_uuid}/contact", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, genericResponse("update_vm_update_contact", entity(client.Vm, client.Update, r.PathValue("instance_uuid"))))
	})
	mux.HandleFunc("POST /api/v1/mvm/instance/{instance_uuid}/contact/update/validate", validateOK)

	mux.HandleFunc("PUT /api/v1/mvm/instance/{instance_uuid}/labels", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, genericResponse("update_vm_update_labels", entity(client.Vm, client.Update, r.PathValue("instance_uuid"))))
	})
	mux.HandleFunc("POST /api/v1/mvm/instance/{instance_uuid}/labels/update/validate", validateOK)

	mux.HandleFunc("PUT /api/v1/mvm/instance/{instance_uuid}/performanceclass", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, genericResponse("update_vm_performanceclass", entity(client.Vm, client.Update, r.PathValue("instance_uuid"))))
	})
	mux.HandleFunc("POST /api/v1/mvm/instance/{instance_uuid}/performanceclass/update/validate", validateOK)

	// Deprecated UpdateServiceClass.
	mux.HandleFunc("PUT /api/v1/mvm/instance/{instance_uuid}/serviceclass", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, genericResponse("update_vm_serviceclass", entity(client.Vm, client.Update, r.PathValue("instance_uuid"))))
	})
	mux.HandleFunc("POST /api/v1/mvm/instance/{instance_uuid}/serviceclass/update/validate", validateOK)

	mux.HandleFunc("POST /api/v1/mvm/instance/{instance_uuid}/restart", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, genericResponse("update_vm_restart", entity(client.Vm, client.Update, r.PathValue("instance_uuid"))))
	})

	mux.HandleFunc("POST /api/v1/mvm/instance/linux/{instance_uuid}/reinstall", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, genericResponse("update_vm_reinstall", entity(client.Vm, client.Update, r.PathValue("instance_uuid"))))
	})
	mux.HandleFunc("POST /api/v1/mvm/instance/linux/{instance_uuid}/reinstall/validate", validateOK)

	mux.HandleFunc("POST /api/v1/mvm/instance/windows/{instance_uuid}/reinstall", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, genericResponse("update_vm_reinstall", entity(client.Vm, client.Update, r.PathValue("instance_uuid"))))
	})
	mux.HandleFunc("POST /api/v1/mvm/instance/windows/{instance_uuid}/reinstall/validate", validateOK)

	mux.HandleFunc("POST /api/v1/mvm/instance/{instance_uuid}/snapshot", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, genericResponse("update_vm_create_snapshot", entity(client.Snapshot, client.Create, createdSnapshotUUID)))
	})

	mux.HandleFunc("DELETE /api/v1/mvm/instance/{instance_uuid}/snapshot/{snapshot_uuid}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, genericResponse("update_vm_delete_snapshot", entity(client.Snapshot, client.Delete, r.PathValue("snapshot_uuid"))))
	})
}

var validateOK = func(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, &client.ValidationSuccessResponseModel{Success: true})
}

// entity builds a response entity reference.
func entity(entityType client.EntityType, crudOperation client.EntityCrudOperation, entityUUID string) client.Entity {
	return client.Entity{
		CrudOperation: crudOperation,
		Type:          entityType,
		Uuid:          uuid.MustParse(entityUUID),
	}
}

// createdDisksResponse reports one freshly created disk entity per requested disk.
func createdDisksResponse(n int) *client.GenericRequestResponseModel {
	entities := make([]client.Entity, 0, n)
	for i := 0; i < n; i++ {
		entities = append(entities, entity(client.Disk, client.Create, uuid.NewString()))
	}
	return genericResponse("update_vm_create_disk", entities...)
}

// genericResponse builds a canned response for a mutation endpoint;
// requestType must be a valid upstream RequestTypeConfig value.
func genericResponse(requestType string, entities ...client.Entity) *client.GenericRequestResponseModel {
	if entities == nil {
		entities = []client.Entity{}
	}
	return &client.GenericRequestResponseModel{
		AutomationId:    1,
		AutomationType:  "vm_instance",
		Entities:        entities,
		OperationStatus: "Requested",
		OperationType:   requestType,
		OperationUuid:   uuid.New(),
	}
}

func defaultLocations() *client.VMInstanceGetLocationsResponseModel {
	return &client.VMInstanceGetLocationsResponseModel{
		Locations: []client.NucleusDBLocations{
			{LocationUuid: uuidPtr("8d0f3da7-2e4b-6275-9b3a-910b733acf71"), LocationTitle: "Nürnberg", Tenant: "ftap"},
			{LocationUuid: uuidPtr("c5f0b5d0-77b8-10b1-63dd-7f6a624e00b5"), LocationTitle: "Stuttgart", Tenant: "ftap"},
		},
	}
}

func defaultDatacenters() *client.VMInstanceGetDatacentersResponseModel {
	return &client.VMInstanceGetDatacentersResponseModel{
		Datacenters: []client.NucleusDBDatacenters{
			{DatacenterUuid: uuidPtr("8d0f3da7-2e4b-6275-9b3a-910b733acf71"), DatacenterTitle: "Nürnberg (RZ1)", LocationUuid: uuid.MustParse("8d0f3da7-2e4b-6275-9b3a-910b733acf71")},
			{DatacenterUuid: uuidPtr("c5f0b5d0-77b8-10b1-63dd-7f6a624e00b5"), DatacenterTitle: "Stuttgart (RZ1)", LocationUuid: uuid.MustParse("c5f0b5d0-77b8-10b1-63dd-7f6a624e00b5")},
		},
	}
}

func defaultOSs() *client.VMInstanceGetOSSResponseModel {
	return &client.VMInstanceGetOSSResponseModel{
		Oss: []client.NucleusDBOss{
			{OsTitle: "Linux Red Hat Enterprise 7", OsType: "linux", OsVersion: "7_RHEL", OsUuid: uuidPtr("0c1b9938-258a-1308-4e4d-988d0742de4f"), Tenant: "ftap"},
			{OsTitle: "Windows Server 2016 Standard", OsType: "windows", OsVersion: "2016_STD", OsUuid: uuidPtr("0475f7bd-f538-2b71-07f3-3439ad4b5000"), Tenant: "ftap"},
			{OsTitle: "Linux Red Hat Enterprise 8", OsType: "linux", OsVersion: "8_RHEL", OsUuid: uuidPtr("e3ebdbbe-a307-e99e-9c6b-4f35e1873c80"), Tenant: "ftap"},
			{OsTitle: "Windows Server 2019 Standard", OsType: "windows", OsVersion: "2019_STD", OsUuid: uuidPtr("10ab5f22-80af-5bee-8787-db6d8c6a0dd3"), Tenant: "ftap"},
			{OsTitle: "Windows Server 2022 Standard", OsType: "windows", OsVersion: "2022_STD", OsUuid: uuidPtr("61121fe8-d0f8-5098-66f4-56be969626d8"), Tenant: "ftap"},
			{OsTitle: "Linux Red Hat Enterprise 9", OsType: "linux", OsVersion: "9_RHEL", OsUuid: uuidPtr("29512413-f6c3-4837-ecfc-1f8072064ac7"), Tenant: "ftap"},
			{OsTitle: "Windows 11 Enterprise", OsType: "vdi", OsVersion: "11_ENT", OsUuid: uuidPtr("89038441-837e-2a79-1181-ed0ac1fc5e00"), Tenant: "ftap"},
			{OsTitle: "Windows Server 2025 Standard", OsType: "windows", OsVersion: "2025_STD", OsUuid: uuidPtr("6d66471b-a89f-25ef-5bf2-1eb4f4155676"), Tenant: "ftap"},
			{OsTitle: "Kali 2025.2 Appliance", OsType: "linux", OsVersion: "Kali_APPL", OsUuid: uuidPtr("3108baf3-bb86-8258-5afd-6146d8870e10"), Tenant: "ftap"},
			{OsTitle: "Kiteworks Appliance", OsType: "linux-appliance", OsVersion: "Kite_APPL", OsUuid: uuidPtr("f6718c16-9319-f494-35be-46f5a4538ab1"), Tenant: "ftap"},
		},
	}
}

func defaultStageTypes() *client.VMInstanceGetStageTypesResponseModel {
	return &client.VMInstanceGetStageTypesResponseModel{
		StageTypes: []client.NucleusDBStageTypes{
			{StageTypeUuid: uuidPtr("f04ac2b8-8157-352a-c0f1-36a59a58d841"), StageTypeTitle: "Entwicklung"},
			{StageTypeUuid: uuidPtr("410cda2a-5810-135c-f25c-48a8200ab112"), StageTypeTitle: "Produktion"},
			{StageTypeUuid: uuidPtr("c3739ef4-11f1-eaa8-4fcc-717aeaad508e"), StageTypeTitle: "Test"},
			{StageTypeUuid: uuidPtr("853b452e-bb72-a743-f1b5-b308387cdb41"), StageTypeTitle: "Abnahme"},
		},
	}
}

func defaultVlans() *client.VMInstanceGetVlansResponseModel {
	return &client.VMInstanceGetVlansResponseModel{
		Vlans: []client.NucleusDBVlans{
			{
				VlanUuid:        uuidPtr("ee8e4fe8-ecda-45bd-467f-c84a9a17704e"),
				VlanId:          2001,
				PodTitle:        "POD01",
				PodUuid:         uuidPtr("ef2465a1-0eb9-4bc4-0645-da84f1397482"),
				SubnetTitle:     "subnet-mgmt-vlan2001",
				Subnet:          "100.64.1.0",
				Subnetmask:      "24",
				Gateway:         "100.64.1.1",
				IpRangeStart:    "100.64.1.33",
				IpRangeEnd:      "100.64.1.254",
				UseDhcp:         false,
				StageTypeTitle:  "Produktion",
				StageTypeUuid:   uuidPtr("410cda2a-5810-135c-f25c-48a8200ab112"),
				Tenant:          "fac7f4b6-bd59-fef7-cd45-dcaddb43e523",
				DatacenterUuid:  uuid.MustParse("8d0f3da7-2e4b-6275-9b3a-910b733acf71"),
				DatacenterTitle: "Nürnberg (RZ1)",
				LocationUuid:    uuid.MustParse("8d0f3da7-2e4b-6275-9b3a-910b733acf71"),
				DomainUuid:      uuidPtr("53ab00bc-c863-78da-869f-f80063372c74"),
				DomainFqdn:      strPtr("corp.example.com"),
			},
			{
				VlanUuid:        uuidPtr("d35e8a17-6292-aacd-7905-d228ef560f68"),
				VlanId:          2008,
				PodTitle:        "POD01",
				PodUuid:         uuidPtr("ef2465a1-0eb9-4bc4-0645-da84f1397482"),
				SubnetTitle:     "subnet-svc-vlan2008",
				Subnet:          "100.64.8.0",
				Subnetmask:      "24",
				Gateway:         "100.64.8.1",
				IpRangeStart:    "100.64.8.33",
				IpRangeEnd:      "100.64.8.254",
				UseDhcp:         false,
				StageTypeTitle:  "Produktion",
				StageTypeUuid:   uuidPtr("410cda2a-5810-135c-f25c-48a8200ab112"),
				Tenant:          "fac7f4b6-bd59-fef7-cd45-dcaddb43e523",
				DatacenterUuid:  uuid.MustParse("c5f0b5d0-77b8-10b1-63dd-7f6a624e00b5"),
				DatacenterTitle: "Stuttgart (RZ1)",
				LocationUuid:    uuid.MustParse("c5f0b5d0-77b8-10b1-63dd-7f6a624e00b5"),
				DomainUuid:      uuidPtr("53ab00bc-c863-78da-869f-f80063372c74"),
				DomainFqdn:      strPtr("corp.example.com"),
			},
		},
	}
}

func defaultLDAPs() *client.TenantGetLDAPsResponseModel {
	return &client.TenantGetLDAPsResponseModel{
		Ldaps: []client.NucleusDBLDAPs{
			{
				LdapUuid: uuidPtr("8e4912ec-de8c-944e-ef72-7d0b6f0b472b"),
				LdapFqdn: "ldap.example.com",
				Tenant:   "ftap",
			},
		},
	}
}

func defaultContacts() *client.TenantGetContactsResponseModel {
	return &client.TenantGetContactsResponseModel{
		Contacts: []client.NucleusDBContacts{
			{
				ContactUuid: uuidPtr(createdContactUUID),
				Firstname:   "Max",
				Lastname:    "Mustermann",
				Department:  "IT Operations",
				Phone:       "+49 911 123456",
				Mailaddress: "max.mustermann@example.com",
				Tenant:      "ftap",
			},
			{
				ContactUuid: uuidPtr("b7e2d9a4-1c3f-4e5a-8b6d-2f4a6c8e0d12"),
				Firstname:   "Erika",
				Lastname:    "Example",
				Department:  "Finance",
				Phone:       "+49 711 987654",
				Mailaddress: "erika.example@example.com",
				Tenant:      "ftap",
			},
		},
	}
}

func defaultDomains() *client.TenantGetDomainsResponseModel {
	return &client.TenantGetDomainsResponseModel{
		Domains: []client.NucleusDBDomains{
			{
				DomainUuid:  uuidPtr("53ab00bc-c863-78da-869f-f80063372c74"),
				DomainFqdn:  "corp.example.com",
				Tenant:      "ftap",
				TenantTitle: "FITS Tenant",
				Datacenters: &[]client.NucleusDBDatacenter{
					{DatacenterUuid: uuid.MustParse("8d0f3da7-2e4b-6275-9b3a-910b733acf71"), DatacenterTitle: "Nürnberg (RZ1)", LocationUuid: uuid.MustParse("8d0f3da7-2e4b-6275-9b3a-910b733acf71")},
				},
			},
		},
	}
}

const (
	windowsVMUUID        = "9037fff6-0ef0-339a-443a-4f37a53cdf59"
	linuxVMUUID          = "6d9306ed-7bb2-c8b3-2f9c-ac1a70cf489c"
	createdContactUUID   = "43920c7c-6f51-f3cb-ec54-4c226556118f"
	createdInterfaceUUID = "11111111-2222-3333-4444-555555555555"
	createdSnapshotUUID  = "11111111-2222-3333-4444-777777777777"
)

func defaultVMs() *client.VMInstanceGetVMsResponseModel {
	windows := client.NucleusDBWindowsVMs{
		VmUuid:        uuidPtr(windowsVMUUID),
		VmFqdn:        "vm-win01.example.com",
		Status:        "active",
		StageTypeUuid: uuid.MustParse("410cda2a-5810-135c-f25c-48a8200ab112"),
		Interfaces:    &[]client.NucleusDBInterface{{InterfaceUuid: uuidPtr("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"), VlanUuid: uuid.MustParse("ee8e4fe8-ecda-45bd-467f-c84a9a17704e"), Ipaddress: "10.0.0.11", Macaddress: "AA:BB:CC:DD:EE:01"}},
		Encrypted:     false,
		Disks:         &[]client.NucleusDBWindowsDisk{{AutoExtend: false, DiskSizeGb: 50, DiskUuid: uuid.MustParse("bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbb1"), Driveletter: "C", DiskType: "os"}, {AutoExtend: false, DiskSizeGb: 50, DiskUuid: uuid.MustParse("bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbb2"), Driveletter: "F", DiskType: "system"}, {AutoExtend: false, DiskSizeGb: 100, DiskUuid: uuid.MustParse("bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbb3"), Driveletter: "D", DiskType: "data"}},
		LocationUuid:  uuidPtr("8d0f3da7-2e4b-6275-9b3a-910b733acf71"),
		DomainUuid:    uuidPtr("53ab00bc-c863-78da-869f-f80063372c74"),
		DomainFqdn:    strPtr("corp.example.com"),
		ProjectUuid:   uuid.MustParse("e8b24441-2712-4dc0-878f-503f53102b28"),
		Tenant:        "ftap",
		Contract:      true,
		Serviceclass:  "sz3",
		Availability:  "v3",
		Cpu:           8,
		Ram:           32 * 1024,
		ServiceId:     "application_server",
		ServiceTitle:  "Application Server",
		ContactUuid:   uuid.MustParse("43920c7c-6f51-f3cb-ec54-4c226556118f"),
		OsUuid:        uuid.MustParse("61121fe8-d0f8-5098-66f4-56be969626d8"),
		OsTitle:       "Windows Server 2022 Standard",
		OsType:        "windows",
		OrderNumber:   "12345",
		Labels:        mapPtr(map[string]interface{}{"accounting_key": "AK-WIN-1"}),
		Billable:      true,
	}
	linux := client.NucleusDBLinuxVMs{
		VmUuid:        uuidPtr(linuxVMUUID),
		VmFqdn:        "vm-lin01.example.com",
		Status:        "active",
		StageTypeUuid: uuid.MustParse("410cda2a-5810-135c-f25c-48a8200ab112"),
		Interfaces:    &[]client.NucleusDBInterface{{InterfaceUuid: uuidPtr("cccccccc-cccc-cccc-cccc-cccccccccccc"), VlanUuid: uuid.MustParse("d35e8a17-6292-aacd-7905-d228ef560f68"), Ipaddress: "10.0.0.21", Macaddress: "AA:BB:CC:DD:EE:02"}},
		Encrypted:     false,
		Disks:         &[]client.NucleusDBLinuxDisk{{AutoExtend: false, DiskSizeGb: 50, DiskUuid: uuid.MustParse("dddddddd-dddd-dddd-dddd-ddddddddddd1"), Mountpoint: "/", DiskType: "os"}, {AutoExtend: false, DiskSizeGb: 50, DiskUuid: uuid.MustParse("dddddddd-dddd-dddd-dddd-ddddddddddd2"), Mountpoint: "/appdata", DiskType: "system"}, {AutoExtend: true, DiskSizeGb: 100, DiskUuid: uuid.MustParse("dddddddd-dddd-dddd-dddd-ddddddddddd3"), Mountpoint: "/data", DiskType: "data"}, {AutoExtend: false, DiskSizeGb: 200, DiskUuid: uuid.MustParse("dddddddd-dddd-dddd-dddd-ddddddddddd4"), Mountpoint: "/backup", DiskType: "data"}},
		LocationUuid:  uuidPtr("c5f0b5d0-77b8-10b1-63dd-7f6a624e00b5"),
		LdapUuid:      uuidPtr("eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee"),
		LdapFqdn:      strPtr("ldap.example.com"),
		ProjectUuid:   uuid.MustParse("e8b24441-2712-4dc0-878f-503f53102b28"),
		Tenant:        "ftap",
		Contract:      false,
		Serviceclass:  "sz1",
		Availability:  "v1",
		Cpu:           2,
		Ram:           4 * 1024,
		ServiceId:     "application_server",
		ServiceTitle:  "Application Server",
		ContactUuid:   openapi_types.UUID{},
		OsUuid:        uuid.MustParse("29512413-f6c3-4837-ecfc-1f8072064ac7"),
		OsTitle:       "Linux Red Hat Enterprise 9",
		OsType:        "linux",
		OrderNumber:   "12345",
		Labels:        mapPtr(map[string]interface{}{"accounting_key": "AK-LIN-1"}),
		Snapshots:     &[]client.NucleusDBSnapshot{{Name: "before-upgrade", SnapshotUuid: uuid.MustParse("ffffffff-ffff-ffff-ffff-fffffffffff1")}},
		Billable:      true,
	}

	winItem := client.VMInstanceGetVMsResponseModel_Instances_Item{}
	if err := winItem.FromNucleusDBWindowsVMs(windows); err != nil {
		panic(err)
	}
	linItem := client.VMInstanceGetVMsResponseModel_Instances_Item{}
	if err := linItem.FromNucleusDBLinuxVMs(linux); err != nil {
		panic(err)
	}
	return &client.VMInstanceGetVMsResponseModel{
		Instances: []client.VMInstanceGetVMsResponseModel_Instances_Item{winItem, linItem},
	}
}

func strPtr(s string) *string {
	return &s
}

func uuidPtr(s string) *openapi_types.UUID {
	u, _ := uuid.Parse(s)
	return &u
}

func mapPtr(m map[string]interface{}) *map[string]interface{} {
	return &m
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
