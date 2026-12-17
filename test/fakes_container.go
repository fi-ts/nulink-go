package test

import (
	"net/http"

	"github.com/fi-ts/nulink-go/client"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"
)

const (
	containerUUID = "3b1c7a52-9d84-4f0e-a6b1-5c2e8d7f1a90"
	// containerProject is the project of the first container: the ftap project
	// of the fco-lab, so the container shows up in the lab's project.
	containerProject = "891f4a00-9931-4075-9e65-c4c313238995"
	// foreignContainerUUID belongs to another project, so consumers can test
	// that the project filter keeps it out.
	foreignContainerUUID    = "7e5d9c31-2b6a-4c8f-9e03-1a4b6d8f2c75"
	foreignContainerProject = "0f9c2e64-5a31-4b7d-8c2e-6d1a9f3b7e48"
)

// registerContainerHandlers serves the container endpoints of nulink, the
// backend of the managed VM containers (MVMC).
// Containers use the linux VM model. Only the endpoints of the container
// namespace are served; the day-2 operations of a container are the ones of
// the VM instance endpoints (/api/v1/mvm/instance/{instance_uuid}/...).
func registerContainerHandlers(mux *http.ServeMux) {
	// The optional instance_uuid and project_uuid queries narrow the result; an
	// unknown instance_uuid gets a 404, like for the VM instances.
	mux.HandleFunc("GET /api/v1/container/instance", func(w http.ResponseWriter, r *http.Request) {
		instanceUUID := r.URL.Query().Get("instance_uuid")
		projectUUID := r.URL.Query().Get("project_uuid")

		out := &client.VMInstanceGetLinuxVMsResponseModel{Instances: []client.NucleusDBLinuxVMs{}}
		for _, c := range defaultContainers().Instances {
			if instanceUUID != "" && c.VmUuid.String() != instanceUUID {
				continue
			}
			if projectUUID != "" && c.ProjectUuid.String() != projectUUID {
				continue
			}
			out.Instances = append(out.Instances, c)
		}
		if instanceUUID != "" && len(out.Instances) == 0 {
			http.Error(w, "container instance not found", http.StatusNotFound)
			return
		}
		writeJSON(w, out)
	})

	mux.HandleFunc("POST /api/v1/container/instance", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, genericResponse("create_container_instance", entity(client.Vm, client.Create, containerUUID)))
	})
	mux.HandleFunc("POST /api/v1/container/instance/create/validate", validateOK)

	mux.HandleFunc("DELETE /api/v1/container/instance/{instance_uuid}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, genericResponse("delete_container_instance", entity(client.Vm, client.Delete, r.PathValue("instance_uuid"))))
	})
	mux.HandleFunc("POST /api/v1/container/instance/{instance_uuid}/delete/validate", validateOK)
}

func defaultContainers() *client.VMInstanceGetLinuxVMsResponseModel {
	own := client.NucleusDBLinuxVMs{
		VmUuid:        uuidPtr(containerUUID),
		VmFqdn:        "ctr-app01.example.com",
		Status:        "active",
		StageTypeUuid: uuid.MustParse("410cda2a-5810-135c-f25c-48a8200ab112"),
		Interfaces:    &[]client.NucleusDBInterface{{InterfaceUuid: uuidPtr("12121212-1212-1212-1212-121212121212"), VlanUuid: uuid.MustParse("d35e8a17-6292-aacd-7905-d228ef560f68"), Ipaddress: "10.0.0.31", Macaddress: "AA:BB:CC:DD:EE:03"}},
		Encrypted:     false,
		Disks:         &[]client.NucleusDBLinuxDisk{{AutoExtend: false, DiskSizeGb: 50, DiskUuid: uuid.MustParse("34343434-3434-3434-3434-343434343431"), Mountpoint: "/", DiskType: "os"}, {AutoExtend: true, DiskSizeGb: 100, DiskUuid: uuid.MustParse("34343434-3434-3434-3434-343434343432"), Mountpoint: "/data", DiskType: "data"}},
		LocationUuid:  uuidPtr("c5f0b5d0-77b8-10b1-63dd-7f6a624e00b5"),
		LdapUuid:      uuidPtr("8e4912ec-de8c-944e-ef72-7d0b6f0b472b"),
		LdapFqdn:      strPtr("ldap.example.com"),
		ProjectUuid:   uuid.MustParse(containerProject),
		Tenant:        "ftap",
		Contract:      false,
		Serviceclass:  "sz2",
		Availability:  "v2",
		Cpu:           4,
		Ram:           8 * 1024,
		ServiceId:     "container_server",
		ServiceTitle:  "Container Server",
		ContactUuid:   uuid.MustParse(createdContactUUID),
		OsUuid:        uuid.MustParse("29512413-f6c3-4837-ecfc-1f8072064ac7"),
		OsTitle:       "Linux Red Hat Enterprise 9",
		OsType:        "linux",
		OrderNumber:   "12345",
		Labels:        mapPtr(map[string]interface{}{"accounting_key": "AK-CTR-1"}),
		Billable:      true,
	}

	foreign := own
	foreign.VmUuid = uuidPtr(foreignContainerUUID)
	foreign.VmFqdn = "ctr-other01.example.com"
	foreign.ProjectUuid = openapi_types.UUID(uuid.MustParse(foreignContainerProject))
	foreign.Labels = mapPtr(map[string]interface{}{"accounting_key": "AK-CTR-2"})

	return &client.VMInstanceGetLinuxVMsResponseModel{
		Instances: []client.NucleusDBLinuxVMs{own, foreign},
	}
}
