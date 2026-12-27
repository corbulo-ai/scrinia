package memgraph

import "github.com/corbulo-ai/scrinia/internal/model"

// The stored file roles: the file table's path-convention roles (FileTable.Conventions,
// classified once at the census by discover.RoleConventions), read as the roles roleSample on of fileRoles.

// storedRoles are the file table's role bits, by role (roleSample on).
var storedRoles = map[fileRole]model.FileRoles{roleSample: model.FileRoleSample, roleController: model.FileRoleController,
	roleService: model.FileRoleService, roleRepository: model.FileRoleRepository, roleModel: model.FileRoleModel,
	roleDTO: model.FileRoleDTO, roleWorker: model.FileRoleWorker, roleComponent: model.FileRoleComponent,
	roleMigration: model.FileRoleMigration, roleModule: model.FileRoleModule, roleUtility: model.FileRoleUtility,
	roleValidator: model.FileRoleValidator}

// storedFileRoles notes file node n's stored roles (roleSample on): a role its path states holds, any other is
// decided absent; a generation that does not record them leaves each undecided (NotBuilt).
func (gr *Graph) storedFileRoles(n uint32, held *[roleCount]bool, note func(fileRole, *roleOpen)) {
	t, row := &gr.g.Manifest.Files, int(n-gr.fileBase)
	if t.RolesStated != 1 || row >= len(t.Conventions) {
		o := &roleOpen{kind: "absent", reason: model.ReasonNotBuilt,
			detail: "the generation does not record the file's path-convention roles"}
		for r := roleSample; r < roleCount; r++ {
			note(r, o)
		}
		return
	}
	for r := roleSample; r < roleCount; r++ {
		if t.Conventions[row]&storedRoles[r] != 0 {
			held[r] = true
		}
	}
}
