package model

// FileRoles is a set of the roles a file holds in its program's architecture that its path states by convention, beyond the roles a reader joins from the file's own functions (router, handler, data, …): a
// directory or file-name form a framework or community documents (a controllers/ directory, a user.service.ts name,
// Django's models.py), classified once at the census by one owned classifier (discover.RoleConventions). Never a
// guess: a path without such a form has no role.
type FileRoles uint16

// File roles.
const (
	FileRoleSample     FileRoles = 1 << iota // an example or sample program
	FileRoleController                       // a request controller or view
	FileRoleService                          // a service: a provider of business logic
	FileRoleRepository                       // a data repository
	FileRoleModel                            // a persisted model or entity
	FileRoleDTO                              // a data-transfer or validated schema object
	FileRoleWorker                           // a background worker, job or task
	FileRoleComponent                        // a user-interface component
	FileRoleMigration                        // a schema migration
	FileRoleModule                           // a dependency-injection module
	FileRoleUtility                          // shared utility code: helpers no layer owns
	FileRoleValidator                        // input validation
)
