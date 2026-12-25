package main

import rego.v1

# 1. Forbid local filesystem replace directives that break reproducible builds and CI.
deny contains msg if {
	some mod in input.modules
	replace := mod.Replace
	is_object(replace)
	is_local_replace(replace.Path)
	msg := sprintf("Module '%s' uses forbidden local replace path '%s'.", [mod.Path, replace.Path])
}

is_local_replace(path) if {
	startswith(path, ".")
}

is_local_replace(path) if {
	startswith(path, "/")
}

# 2. Require a valid domain-qualified module path on the main module.
deny contains msg if {
	some mod in input.modules
	mod.Main == true
	not regex.match(`^[a-z0-9-]+(\.[a-z0-9-]+)+/.+$`, mod.Path)
	msg := sprintf("Main module path '%s' must include a valid domain and path.", [mod.Path])
}

# 3. Require Go 1.26 or newer in go.mod.
deny contains msg if {
	some mod in input.modules
	mod.Main == true
	not has_min_go_version(object.get(mod, "GoVersion", ""))
	msg := sprintf("Main module '%s' must declare Go >= 1.26 (found '%s').", [mod.Path, object.get(mod, "GoVersion", "")])
}

has_min_go_version(ver) if {
	parts := split(ver, ".")
	count(parts) >= 2
	major := to_number(parts[0])
	minor := to_number(parts[1])
	major == 1
	minor >= 26
}

has_min_go_version(ver) if {
	parts := split(ver, ".")
	count(parts) >= 1
	to_number(parts[0]) > 1
}

# 4. Forbid deprecated legacy modules that have modern standard replacements.
forbidden_modules := {
	"github.com/pkg/errors",
	"github.com/golang/protobuf",
}

deny contains msg if {
	some mod in input.modules
	mod.Path in forbidden_modules
	msg := sprintf("Module '%s' is forbidden; migrate to the modern standard replacement.", [mod.Path])
}
