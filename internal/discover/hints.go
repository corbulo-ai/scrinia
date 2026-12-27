package discover

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// dirHints are the directory-name conventions older classifiers decided from (the engines' test-path and
// generated-path rules, the graph's file roles and skip list). They are recorded as hints with basis Convention
// and never decide a class or a skip (S1-7).
var dirHints = map[string]model.PathHints{
	"third_party": model.HintThirdParty, "third-party": model.HintThirdParty, "thirdparty": model.HintThirdParty,
	"node_modules": model.HintForeignVendor, "bower_components": model.HintForeignVendor,
	"test": model.HintTestTree, "tests": model.HintTestTree, "testdata": model.HintTestTree,
	"fixtures": model.HintTestTree, "fixture": model.HintTestTree, "mocks": model.HintTestTree,
	"mock": model.HintTestTree, "e2e": model.HintTestTree, "__tests__": model.HintTestTree,
	"__mocks__": model.HintTestTree, "testsuite": model.HintTestTree, "integration_tests": model.HintTestTree,
	"examples": model.HintExamples, "example": model.HintExamples, "samples": model.HintExamples,
	"sample": model.HintExamples, "demo": model.HintExamples, "demos": model.HintExamples,
	"scripts": model.HintTooling, "script": model.HintTooling, "tools": model.HintTooling,
	"tooling": model.HintTooling, "hack": model.HintTooling, "ci": model.HintTooling,
	"generators": model.HintTooling, "scaffolding": model.HintTooling,
	"build": model.HintBuildOutput, "dist": model.HintBuildOutput, "out": model.HintBuildOutput,
	"bin": model.HintBuildOutput, "target": model.HintBuildOutput, "obj": model.HintBuildOutput,
	"generated": model.HintGeneratedDir, "gen": model.HintGeneratedDir, "__generated__": model.HintGeneratedDir,
	"sqlcgen": model.HintGeneratedDir, "applyconfigurations": model.HintGeneratedDir,
	"docs": model.HintDocs, "doc": model.HintDocs, "documentation": model.HintDocs,
}

// dirRoles are the directory-name conventions that state a file's role in its program's architecture (basis Convention): a file under one of these directories holds the role. Examples and samples are the
// sample role (the HintExamples directories).
var dirRoles = map[string]model.FileRoles{
	"examples": model.FileRoleSample, "example": model.FileRoleSample, "samples": model.FileRoleSample,
	"sample": model.FileRoleSample, "demo": model.FileRoleSample, "demos": model.FileRoleSample,
	"controllers": model.FileRoleController, "controller": model.FileRoleController,
	"services":     model.FileRoleService,
	"repositories": model.FileRoleRepository, "repository": model.FileRoleRepository,
	"models": model.FileRoleModel, "entities": model.FileRoleModel,
	"dto": model.FileRoleDTO, "dtos": model.FileRoleDTO,
	"workers": model.FileRoleWorker, "jobs": model.FileRoleWorker,
	"components": model.FileRoleComponent,
	"migrations": model.FileRoleMigration,
	"utils":      model.FileRoleUtility, "util": model.FileRoleUtility, "utilities": model.FileRoleUtility,
	"helpers": model.FileRoleUtility, "helper": model.FileRoleUtility,
	"validators": model.FileRoleValidator, "validator": model.FileRoleValidator, "validation": model.FileRoleValidator,
}

// nameRoles are the file-name conventions that state a role: a base name's dotted role segment before its
// extension (user.controller.ts, the NestJS and Angular naming), or a whole base name a framework fixes (Django's
// models.py, views.py, serializers.py; Celery's tasks.py).
var (
	segmentRoles = map[string]model.FileRoles{"controller": model.FileRoleController, "service": model.FileRoleService,
		"repository": model.FileRoleRepository, "entity": model.FileRoleModel, "model": model.FileRoleModel,
		"dto": model.FileRoleDTO, "component": model.FileRoleComponent, "module": model.FileRoleModule,
		"migration": model.FileRoleMigration, "processor": model.FileRoleWorker, "util": model.FileRoleUtility,
		"utils": model.FileRoleUtility, "helper": model.FileRoleUtility, "validator": model.FileRoleValidator}
	baseRoles = map[string]model.FileRoles{"models.py": model.FileRoleModel, "views.py": model.FileRoleController,
		"serializers.py": model.FileRoleDTO, "tasks.py": model.FileRoleWorker, "validators.py": model.FileRoleValidator}
)

// RoleConventions are the roles path p states by convention (case-insensitive): its directory elements', its base
// name's dotted role segment (a name of three dotted parts or more: the segment before the extension) and a whole
// base name a framework fixes. It is the one classifier of path role conventions.
func RoleConventions(p string) model.FileRoles {
	var r model.FileRoles
	parts := strings.Split(strings.ToLower(p), "/")
	for _, dir := range parts[:len(parts)-1] {
		r |= dirRoles[dir]
	}
	base := parts[len(parts)-1]
	r |= baseRoles[base]
	if seg := strings.Split(base, "."); len(seg) >= 3 {
		r |= segmentRoles[seg[len(seg)-2]]
	}
	return r
}

// pathHints returns the hints of a path's directory elements (case-insensitive).
func pathHints(p string) model.PathHints {
	var h model.PathHints
	parts := strings.Split(strings.ToLower(p), "/")
	for _, dir := range parts[:len(parts)-1] {
		h |= dirHints[dir]
	}
	return h
}
