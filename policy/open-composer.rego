package main

import rego.v1

# 1. Forbid any replace directive in go.mod to preserve supply-chain reproducibility.
deny contains msg if {
	some mod in input.modules
	replace := mod.Replace
	is_object(replace)
	msg := sprintf("Module '%s' uses forbidden replace directive '%s'.", [mod.Path, replace.Path])
}

# 2. Require pinned release tags (no untagged v0.0.0-* pseudo-versions) on core SDKs.
core_sdks := {
	"ergo.services/ergo",
	"github.com/a2aproject/a2a-go/v2",
	"github.com/modelcontextprotocol/go-sdk",
}

deny contains msg if {
	some mod in input.modules
	mod.Path in core_sdks
	startswith(object.get(mod, "Version", ""), "v0.0.0-")
	msg := sprintf("Core SDK '%s' must use a tagged release instead of pseudo-version '%s'.", [mod.Path, mod.Version])
}

# 3. Forbid deprecated or known high-risk legacy modules across the entire graph.
extra_forbidden_modules := {
	"gopkg.in/yaml.v2",
	"github.com/dgrijalva/jwt-go",
	"github.com/satori/go.uuid",
	"github.com/gorilla/mux",
}

deny contains msg if {
	some mod in input.modules
	mod.Path in extra_forbidden_modules
	msg := sprintf("Module '%s' is forbidden by open-composer supply-chain policy.", [mod.Path])
}
