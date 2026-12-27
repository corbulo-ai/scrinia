// Package kubernetes is the catalogue of Kubernetes manifests (format yaml): the environment a workload's containers
// start with, the keys of the ConfigMaps and Secrets it is taken from, and how the workload is run (§3.9).
package kubernetes

import (
	"slices"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const source = "kubernetes.io/docs/reference/kubernetes-api: core/v1 Container (env: name, value, valueFrom; envFrom; " +
	"$(NAME) expansion; command, args, probes, ports, resources), PodSpec (restartPolicy, terminationGracePeriodSeconds: 30), " +
	"DeploymentSpec, StatefulSetSpec, DaemonSetSpec, JobSpec, CronJobSpec, HorizontalPodAutoscalerSpec with their defaults, PodTemplateSpec, ConfigMap (data), Secret (data is base64, stringData is text), List (items: objects of any kind)"

// The objects' cells are named by kind and name: configmap/<name>/<key>, secret/<name>/<key>.
const (
	configMap = "configmap/"
	secret    = "secret/"
)

// Package is the kubernetes catalogue package.
var Package = &c.Package{ID: 202, Name: "kubernetes", Docs: []c.DocRule{
	workload([]c.DocKind{kind("v1", "Pod")}, []string{"spec"}, restart("Always", "spec")),
	workload([]c.DocKind{kind("apps/", "Deployment")}, template,
		restart("Always", template...),
		run(model.KeyRunCopies, "1", "spec", "replicas"),
		run(model.KeyRunReplace, "RollingUpdate", "spec", "strategy", "type")),
	workload([]c.DocKind{kind("apps/", "StatefulSet")}, template,
		restart("Always", template...),
		run(model.KeyRunCopies, "1", "spec", "replicas"),
		run(model.KeyRunReplace, "RollingUpdate", "spec", "updateStrategy", "type")),
	workload([]c.DocKind{kind("apps/", "DaemonSet")}, template, // one copy on each node: no file states how many
		restart("Always", template...),
		run(model.KeyRunReplace, "RollingUpdate", "spec", "updateStrategy", "type")),
	workload([]c.DocKind{kind("apps/", "ReplicaSet"), kind("v1", "ReplicationController")}, template,
		restart("Always", template...),
		run(model.KeyRunCopies, "1", "spec", "replicas")),
	workload([]c.DocKind{kind("batch/", "Job")}, template, job("spec")...),
	workload([]c.DocKind{kind("batch/", "CronJob")}, append(cronJob, "template", "spec"), append(job(cronJob...),
		run(model.KeyRunSchedule, "", "spec", "schedule"),
		run(model.KeyRunOverlap, "Allow", "spec", "concurrencyPolicy"))...),
	{Format: "yaml", Match: c.DocMatch{Kinds: []c.DocKind{kind("autoscaling/", "HorizontalPodAutoscaler")}}, Source: source, Entries: []c.DocEntry{
		scaled(model.KeyRunCopiesMin, "1", "minReplicas"), scaled(model.KeyRunCopiesMax, "", "maxReplicas")}},
	object(kind("v1", "ConfigMap"), c.DocEntry{At: []string{"data"}, Prefix: configMap}),
	withheld(object(kind("v1", "Secret"), c.DocEntry{At: []string{"stringData"}, Prefix: secret}, c.DocEntry{At: []string{"data"}, Prefix: secret})),
	// The items of a SecretList declare no kind of their own: the whole list is withheld.
	withheld(c.DocRule{Format: "yaml", Match: c.DocMatch{Kinds: []c.DocKind{kind("v1", "SecretList")}}, Source: source}),
	{Format: "yaml", Match: c.DocMatch{Kinds: []c.DocKind{kind("v1", "List")}}, Items: []string{"items"}, Source: source},
}}

func kind(group, name string) c.DocKind {
	return c.DocKind{GroupField: "apiVersion", KindField: "kind", Group: group, Kind: name}
}

// named is the object a document declares, by its metadata.name.
func named() c.DocScope {
	return c.DocScope{Depth: c.DocRoot, Kind: model.DataScopeObject, NameField: []string{"metadata", "name"}}
}

// template is where the kinds that keep pods running hold their pod specification; cronJob is where a CronJob holds the
// specification of its jobs.
var (
	template = []string{"spec", "template", "spec"}
	cronJob  = []string{"spec", "jobTemplate", "spec"}
)

// run is a property of how the pods of a document's object are run, at the member path at, with the value the API
// documents for one not stated.
func run(role model.KeyRole, unsaid string, at ...string) c.DocEntry {
	return c.DocEntry{At: at, Form: c.FormValue, Role: role, Default: unsaid, Scopes: []c.DocScope{named()}}
}

// restart is the restart policy of the pod specification at pod.
func restart(unsaid string, pod ...string) c.DocEntry {
	return run(model.KeyRunRestart, unsaid, append(append([]string{}, pod...), "restartPolicy")...)
}

// job is how the pods of the job specification at spec are run. A job must state its restart policy.
func job(spec ...string) []c.DocEntry {
	at := func(segs ...string) []string { return append(append([]string{}, spec...), segs...) }
	return []c.DocEntry{
		restart("", at("template", "spec")...),
		run(model.KeyRunCopies, "1", at("parallelism")...),
		run(model.KeyRunAttempts, "6", at("backoffLimit")...),
		run(model.KeyRunTimeLimit, "", at("activeDeadlineSeconds")...),
	}
}

// scaled is a property an autoscaler gives the object it scales, named by its scaleTargetRef.
func scaled(role model.KeyRole, unsaid, member string) c.DocEntry {
	return c.DocEntry{At: []string{"spec", member}, Form: c.FormValue, Role: role, Default: unsaid,
		Scopes: []c.DocScope{{Depth: c.DocRoot, Kind: model.DataScopeObject, NameField: []string{"spec", "scaleTargetRef", "name"}}}}
}

// workload is the rule of the kinds whose pod specification is at the member path pod, with the properties of the object.
func workload(kinds []c.DocKind, pod []string, object ...c.DocEntry) c.DocRule {
	r := c.DocRule{Format: "yaml", Match: c.DocMatch{Kinds: kinds}, Interp: c.InterpKube, Source: source}
	r.Entries = append(slices.Clone(object),
		run(model.KeyRunKind, "", "kind"),
		run(model.KeyRunStopTime, "30", append(append([]string{}, pod...), "terminationGracePeriodSeconds")...))
	for _, list := range []string{"containers", "initContainers"} {
		at := func(segs ...string) []string { return append(append(append([]string{}, pod...), list, "[]"), segs...) }
		scopes := []c.DocScope{named(), {Depth: len(pod) + 1, Kind: model.DataScopeContainer, NameField: []string{"name"}}}
		for _, p := range []struct {
			role model.KeyRole
			at   []string
		}{
			{model.KeyRunImage, []string{"image"}}, {model.KeyRunEntrypoint, []string{"command"}}, {model.KeyRunCommand, []string{"args"}},
			{model.KeyRunDirectory, []string{"workingDir"}}, {model.KeyRunUser, []string{"securityContext", "runAsUser"}},
			{model.KeyRunReady, []string{"readinessProbe"}}, {model.KeyRunAlive, []string{"livenessProbe"}},
			{model.KeyRunPort, []string{"ports", "[]", "containerPort"}}, {model.KeyRunMemory, []string{"resources", "limits", "memory"}},
			{model.KeyRunMount, []string{"volumeMounts", "[]", "mountPath"}},
		} {
			r.Entries = append(r.Entries, c.DocEntry{At: at(p.at...), Form: c.FormValue, Role: p.role, Scopes: scopes})
		}
		r.Entries = append(r.Entries,
			c.DocEntry{At: at("env"), Form: c.FormItem, Role: model.KeySets, Cell: model.CellEnv, KeyField: "name", ValueField: "value", Scopes: scopes,
				Refs: []c.DocRef{
					{At: []string{"valueFrom", "configMapKeyRef"}, NameField: "name", KeyField: "key", Cell: model.CellObjectKey, Prefix: configMap},
					{At: []string{"valueFrom", "secretKeyRef"}, NameField: "name", KeyField: "key", Cell: model.CellObjectKey, Prefix: secret},
				}},
			c.DocEntry{At: at("envFrom", "[]", "configMapRef", "name"), Form: c.FormScalar, Role: model.KeyImportsAll, Cell: model.CellObjectKey, Prefix: configMap, Scopes: scopes},
			c.DocEntry{At: at("envFrom", "[]", "secretRef", "name"), Form: c.FormScalar, Role: model.KeyImportsAll, Cell: model.CellObjectKey, Prefix: secret, Scopes: scopes})
	}
	return r
}

// object is the rule of an object whose members are keys other objects refer to.
func object(k c.DocKind, entries ...c.DocEntry) c.DocRule {
	for i := range entries {
		e := &entries[i]
		e.Form, e.Role, e.Cell = c.FormMember, model.KeySets, model.CellObjectKey
		e.ObjectField, e.Scopes = []string{"metadata", "name"}, []c.DocScope{named()}
	}
	return c.DocRule{Format: "yaml", Match: c.DocMatch{Kinds: []c.DocKind{k}}, Entries: entries, Source: source}
}

// withheld is rule r of a kind that declares its contents secret.
func withheld(r c.DocRule) c.DocRule {
	r.Withheld = true
	return r
}
