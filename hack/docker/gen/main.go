// Copyright (C) 2019-2026 vdaas.org vald team <vald@vdaas.org>
//
// Licensed under the Apache License, Version 2.0 (the "License");
// You may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	https://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package main

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os/signal"
	"path"
	"slices"
	"syscall"
	"text/template"
	"time"

	"github.com/vdaas/vald/internal/conv"
	"github.com/vdaas/vald/internal/errors"
	"github.com/vdaas/vald/internal/file"
	"github.com/vdaas/vald/internal/log"
	"github.com/vdaas/vald/internal/os"
	"github.com/vdaas/vald/internal/safety"
	"github.com/vdaas/vald/internal/strings"
	"github.com/vdaas/vald/internal/sync/errgroup"
	"golang.org/x/tools/go/packages"
	"gopkg.in/yaml.v2"
)

const (
	agent               = "agent"
	agentFaiss          = agent + "-faiss"
	agentNGT            = agent + "-ngt"
	agentZVec           = agent + "-zvec"
	agentSidecar        = agent + "-sidecar"
	bench               = "benchmark"
	benchJob            = bench + "-job"
	benchOperator       = bench + "-operator"
	binfmt              = "binfmt"
	buildbase           = "buildbase"
	buildkit            = "buildkit"
	buildkitSyftScanner = buildkit + "-syft-scanner"
	devContainer        = "dev-container"
	exampleContainer    = "example-client"
	discovererK8s       = "discoverer-k8s"
	gateway             = "gateway"
	gatewayFilter       = gateway + "-filter"
	gatewayLb           = gateway + "-lb"
	gatewayMirror       = gateway + "-mirror"
	helmOperator        = "helm-operator"
	index               = "index"
	indexCorrection     = index + "-correction"
	indexCreation       = index + "-creation"
	indexDeletion       = index + "-deletion"
	indexOperator       = index + "-operator"
	indexSave           = index + "-save"
	managerIndex        = "manager-" + index
	readreplicaRotate   = "readreplica-rotate"
	e2e                 = "e2e"

	vald                  = "vald"
	organization          = "vdaas"
	repository            = organization + "/" + vald
	defaultBinaryDir      = "/usr/bin"
	usrLocal              = "/usr/local"
	usrLocalBinaryDir     = usrLocal + "/bin"
	usrLocalLibDir        = usrLocal + "/lib"
	defaultBuilderImage   = "ghcr.io/" + organization + "/" + vald + "/" + vald + "-" + buildbase
	defaultBuilderTag     = "nightly"
	defaultLanguage       = "en_US.UTF-8"
	defaultMaintainer     = organization + ".org " + vald + " team <" + vald + "@" + organization + ".org>"
	defaultRuntimeImage   = "gcr.io/distroless/static"
	nonrootUser           = "nonroot"
	rootUser              = "root"
	defaultRuntimeTag     = nonrootUser
	defaultRuntimeUser    = nonrootUser + ":" + nonrootUser
	defaultBuildUser      = rootUser + ":" + rootUser
	defaultBuildStageName = "builder"
	maintainerKey         = "MAINTAINER"
	minimumArgumentLength = 2
	defaultUbuntuVersion  = "24.04"

	yearKey = "YEAR"

	// goToolchainMakeArgs is the make variable triple shared by the go/install and
	// go/download invocations (single source: was duplicated on both lines).
	goToolchainMakeArgs = `GOPATH="${GOPATH}" GOROOT="${GOROOT}" GO_VERSION="${GO_VERSION}"`
	// aptInstallFlags is the single apt-get flag set for every generated image.
	aptInstallFlags = "-y --no-install-recommends --fix-missing"

	// ubuntuVersionPathName is the versions/ file that pins the ubuntu builder tag.
	ubuntuVersionPathName      = "UBUNTU_VERSION"
	operatorSDKVersionPathName = "OPERATOR_SDK_VERSION"
	defaultOperatorSDKVersion  = "v1.42"

	// shellStrictOptsKey carries the canonical shell option set from the Makefile
	// (`SHELL_STRICT_OPTS`, the single source of truth for every shell this repo
	// starts). The gen-dockerfile recipe passes it through so generated Dockerfiles
	// can never drift from the make recipes.
	shellStrictOptsKey     = "SHELL_STRICT_OPTS"
	defaultShellStrictOpts = "-euo pipefail"

	goWorkdir   = "${GOPATH}/src/github.com"
	rustWorkdir = "${HOME}/rust/src/github.com"

	ngtPreprocess = "make ngt/install"
	// CC=clang selects ThinLTO + lld automatically (LTO_FLAGS/LLD_FLAGS in the
	// root Makefile, and the ngt/install recipe's own -fuse-ld=lld). Do NOT set
	// CFLAGS/CXXFLAGS here: env-set CFLAGS defeats the Makefile's `?=` AVX-512
	// guard (the exact class of bug fixed in a9f79519f).
	ngtClangLTOPreprocess = `CC=clang CXX=clang++ make ngt/install`
	faissPreprocess       = "make faiss/install"
	usearchPreprocess     = "make usearch/install"

	helmOperatorRootdir   = "/opt/helm"
	helmOperatorWatchFile = helmOperatorRootdir + "/watches.yaml"
	helmOperatorChartsDir = helmOperatorRootdir + "/charts"

	apisProtoPath = "apis/proto/**"

	hackPath = "hack/**"

	chartsValdPath            = "charts/" + vald
	helmOperatorPath          = "charts/operator/helm"
	chartPath                 = chartsValdPath + "/Chart.yaml"
	valuesPath                = chartsValdPath + "/values.yaml"
	templatesPath             = chartsValdPath + "/templates/**"
	helmOperatorChartPath     = helmOperatorPath + "/Chart.yaml"
	helmOperatorValuesPath    = helmOperatorPath + "/values.yaml"
	helmOperatorTemplatesPath = helmOperatorPath + "/templates/**"

	goModPath          = "go.mod"
	goSumPath          = "go.sum"
	trivyConfigPath    = "trivy.yaml"
	trivyIgnoreDirPath = ".trivyignore.d"

	cargoLockPath       = "rust/Cargo.lock"
	cargoTomlPath       = "rust/Cargo.toml"
	rustBinAgentDirPath = "rust/bin/agent"
	rustNgtRsPath       = "rust/libs/ngt-rs/**"
	rustNgtPath         = "rust/libs/ngt/**"
	rustProtoPath       = "rust/libs/proto/**"
	rustZVecPath        = "rust/libs/algorithms/zvec/**"

	excludeTestFilesPath = "!**/*_test.go"
	excludeMockFilesPath = "!**/*_mock.go"

	e2eV2TestPath = "tests/v2"

	versionsPath           = "versions"
	operatorSDKVersionPath = versionsPath + "/OPERATOR_SDK_VERSION"
	goVersionPath          = versionsPath + "/GO_VERSION"
	rustVersionPath        = versionsPath + "/RUST_VERSION"
	faissVersionPath       = versionsPath + "/FAISS_VERSION"
	ngtVersionPath         = versionsPath + "/NGT_VERSION"
	// usearchVersionPath     = versionsPath + "/USEARCH_VERSION" // TODO Future work.

	makefilePath    = "Makefile"
	makefileDirPath = makefilePath + ".d/**"

	amd64Platform  = "linux/amd64"
	arm64Platform  = "linux/arm64"
	multiPlatforms = amd64Platform + "," + arm64Platform

	header = `#
# Copyright (C) 2019-{{.Year}} {{.Maintainer}}
#
# Licensed under the Apache License, Version 2.0 (the "License");
# You may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#    https://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.
#`
)

var license = template.Must(template.New("license").Parse(header + `

# DO_NOT_EDIT this workflow file is generated by https://github.com/` + repository + `/blob/main/hack/docker/gen/main.go

`))

var docker = template.Must(template.New("Dockerfile").Funcs(template.FuncMap{
	"RunCommands": func(commands []string) string {
		if len(commands) == 0 {
			return ""
		}
		var b strings.Builder
		for i, cmd := range commands {
			if i > 0 {
				b.WriteString(" \\\n    && ")
			}
			b.WriteString(cmd)
		}
		return b.String()
	},
	"RunMounts": func(commands []string) string {
		if len(commands) == 0 {
			return ""
		}
		var b strings.Builder
		for i, cmd := range commands {
			if i > 0 {
				b.WriteString(" \\\n    ")
			}
			b.WriteString(cmd)
		}
		return b.String()
	},
	"AptInstall": func() string {
		return "apt-get install " + aptInstallFlags
	},
	"UsesArg": func(data Data, name string) bool {
		token := "${" + name + "}"
		for _, group := range [][]string{
			data.Preprocess,
			data.RunMounts,
			data.RunCommands,
			data.AliasRunCommands,
			data.EnvironmentsSlice,
		} {
			for _, cmd := range group {
				if strings.Contains(cmd, token) {
					return true
				}
			}
		}
		return false
	},
	"ShellInstruction": func() string {
		words := append(strings.Fields(shellStrictOpts()), "-c")
		quoted := make([]string, 0, len(words)+1)
		quoted = append(quoted, `"/bin/bash"`)
		for _, word := range words {
			quoted = append(quoted, `"`+word+`"`)
		}
		return "SHELL [" + strings.Join(quoted, ", ") + "]"
	},
	"StrictSet": func() string {
		return "set " + shellStrictOpts()
	},

	"Entrypoint": func(entries []string) string {
		if len(entries) == 0 {
			return "\"{{.BinDir}}/{{.AppName}}\""
		}
		return "\"" + strings.Join(entries, "\", \"") + "\""
	},
	"PinImage": func(image, tag string) string {
		return pinImageRef(image + ":" + tag)
	},
	"PinExtraImage": func(ref string) string {
		return pinExtraImageRef(ref)
	},
	"ContainerName": func(c ContainerType) string {
		return c.String()
	},
}).Parse(fmt.Sprintf(`# syntax = docker/dockerfile:latest
# check=error=true
%s

# DO_NOT_EDIT this Dockerfile is generated by https://github.com/`+repository+`/blob/main/hack/docker/gen/main.go

{{- if .AliasImage }}
# skipcq: DOK-DL3007
FROM {{PinImage .BuilderImage .BuilderTag}} AS {{.BuildStageName}}
{{- if .AliasRunCommands }}
# hadolint ignore=DL3017,DL3018
# skipcq: DOK-DL3017,DOK-DL3018
RUN {{RunCommands .AliasRunCommands}}
{{- end}}
{{- else}}
{{- range $key, $value := .Arguments }}
ARG {{$key}}={{$value}}
{{- end}}
{{- range $image := .ExtraImages }}
# skipcq: DOK-DL3026,DOK-DL3007
FROM {{PinExtraImage $image}}
{{- end}}
# skipcq: DOK-DL3026,DOK-DL3007
FROM {{PinImage .BuilderImage .BuilderTag}}{{if not (eq (ContainerName .ContainerType) "%s")}} AS {{.BuildStageName}} {{- end}}
LABEL maintainer="{{.Maintainer}}"
# skipcq: DOK-DL3002
USER {{.BuildUser}}
{{- /* Only declare the build args this image's own instructions expand;
       a declared-but-unused ARG is dead configuration. */}}
{{- if UsesArg . "TARGETARCH"}}
ARG TARGETARCH
{{- end}}
{{- if UsesArg . "TARGETOS"}}
ARG TARGETOS
{{- end}}
{{- if UsesArg . "GO_VERSION"}}
ARG GO_VERSION
{{- end}}
{{- if UsesArg . "RUST_VERSION"}}
ARG RUST_VERSION
{{- end}}
ARG BUILDKIT_SBOM_SCAN_STAGE=true
ARG BUILDKIT_SBOM_SCAN_CONTEXT=true
{{- range $keyValue := .EnvironmentsSlice }}
ENV {{$keyValue}}
{{- end}}
WORKDIR {{.RootDir}}/${ORG}/${REPO}
{{- range $files := .ExtraCopies }}
COPY {{$files}}
{{- end}}
{{ShellInstruction}}
#skipcq: DOK-W1001, DOK-SC2046, DOK-SC2086, DOK-DL3008
RUN {{RunMounts .RunMounts}} \
    {{StrictSet}} -x \
    && echo 'Binary::apt::APT::Keep-Downloaded-Packages "true";' > /etc/apt/apt.conf.d/keep-cache \
    && echo 'APT::Install-Recommends "false";' > /etc/apt/apt.conf.d/no-install-recommends \
    && apt-get clean \
    && apt-get update -y \
    && apt-get upgrade -y \
    && {{AptInstall}} \
    build-essential \
    ca-certificates \
    curl \
{{- if eq (ContainerName .ContainerType) "%s"}}
    gnupg \
{{- end}}
    tzdata \
    locales \
    git \
{{- range $epkg := .ExtraPackages }}
    {{$epkg}} \
{{- end}}
    && ldconfig \
    && echo "${LANG} UTF-8" > /etc/locale.gen \
    && ln -fs /usr/share/zoneinfo/${TZ} /etc/localtime \
    && locale-gen ${LANGUAGE} \
    && update-locale LANG=${LANGUAGE} \
    && dpkg-reconfigure -f noninteractive tzdata \
    && apt-get clean \
    && apt-get autoclean -y \
    && apt-get autoremove -y \
    && {{RunCommands .RunCommands}}
{{- if not (eq (ContainerName .ContainerType) "%s")}}
# skipcq: DOK-DL3026,DOK-DL3007
FROM {{PinImage .RuntimeImage .RuntimeTag}}
LABEL maintainer="{{.Maintainer}}"
COPY --from=builder {{.BinDir}}/{{.AppName}} {{.BinDir}}/{{.AppName}}
{{- if .ConfigExists }}
COPY cmd/{{.PackageDir}}/sample.yaml /etc/server/config.yaml
{{- end}}
{{- range $from, $file := .StageFiles }}
COPY --from=builder {{$file}} {{$file}}
{{- end}}
{{- end}}
# skipcq: DOK-DL3002
USER {{.RuntimeUser}}
{{- if .Entrypoints}}
ENTRYPOINT [{{Entrypoint .Entrypoints}}]
{{- else if not (eq (ContainerName .ContainerType) "%s")}}
ENTRYPOINT ["{{.BinDir}}/{{.AppName}}"]
{{- end}}
{{- end}}`, header, DevContainer.String(),
	DevContainer.String(),
	DevContainer.String(),
	DevContainer.String())))

type (
	Workflow struct {
		Jobs        Jobs              `yaml:"jobs"`
		Permissions map[string]string `yaml:"permissions"`
		Name        string            `yaml:"name"`
		On          On                `yaml:"on"`
	}

	On struct {
		Schedule          Schedule    `yaml:"schedule,omitempty"`
		Push              Push        `yaml:"push"`
		PullRequest       PullRequest `yaml:"pull_request"`
		PullRequestTarget PullRequest `yaml:"pull_request_target"`
	}

	Schedule []struct {
		Cron string `yaml:"cron,omitempty"`
	}

	Push struct {
		Branches []string `yaml:"branches"`
		Tags     []string `yaml:"tags"`
	}

	PullRequest struct {
		Types Types `yaml:"types,omitempty"`
		Paths Paths `yaml:"paths"`
	}

	Jobs struct {
		Build  Build   `yaml:"build"`
		Attest *Attest `yaml:"attest,omitempty"`
	}

	Build struct {
		Secrets     map[string]string `yaml:"secrets,omitempty"`
		Permissions map[string]string `yaml:"permissions"`
		With        With              `yaml:"with"`
		Uses        string            `yaml:"uses"`
	}

	Attest struct {
		Secrets     map[string]string `yaml:"secrets,omitempty"`
		Permissions map[string]string `yaml:"permissions"`
		With        AttestWith        `yaml:"with"`
		Uses        string            `yaml:"uses"`
		If          string            `yaml:"if,omitempty"`
		Needs       []string          `yaml:"needs,omitempty"`
	}

	AttestWith struct {
		AlterImageName string `yaml:"alter_image_name"`
		ImageName      string `yaml:"image_name"`
		PrimaryTag     string `yaml:"primary_tag"`
	}

	With struct {
		Target    string `yaml:"target"`
		Platforms string `yaml:"platforms,omitempty"`
	}

	Types []string
	Paths []string

	Data struct {
		Arguments         map[string]string
		Environments      map[string]string
		RootDir           string
		BuildPlatforms    string
		AppName           string
		BinDir            string
		RuntimeTag        string
		BuildStageName    string
		BuildUser         string
		BuilderImage      string
		BuilderTag        string
		Maintainer        string
		Name              string
		PackageDir        string
		RuntimeImage      string
		RuntimeUser       string
		Preprocess        []string
		ExtraImages       []string
		StageFiles        []string
		RunMounts         []string
		Entrypoints       []string
		EnvironmentsSlice []string
		ExtraCopies       []string
		RunCommands       []string
		// AliasRunCommands are RUN steps of an AliasImage (the build
		// RunCommands are never emitted for it).
		AliasRunCommands []string
		ExtraPackages    []string
		PullRequestPaths []string
		ContainerType    ContainerType
		Year             int
		AliasImage       bool
		ConfigExists     bool
	}
	ContainerType int
)

const (
	Go ContainerType = iota
	Rust
	DevContainer
	HelmOperator
	Other
)

func (c ContainerType) String() string {
	return containerTypeName[c]
}

var (
	containerTypeName = map[ContainerType]string{
		Go:           "Go",
		Rust:         "Rust",
		DevContainer: "DevContainer",
		HelmOperator: "HelmOperator",
		Other:        "Other",
	}

	defaultEnvironments = map[string]string{
		"DEBIAN_FRONTEND": "noninteractive",
		"HOME":            "/" + rootUser,
		"USER":            rootUser,
		"INITRD":          "No",
		"LANG":            defaultLanguage,
		"LANGUAGE":        defaultLanguage,
		"LC_ALL":          defaultLanguage,
		"ORG":             organization,
		"TZ":              "Etc/UTC",
		"PATH":            "${PATH}:" + usrLocalBinaryDir,
		"REPO":            vald,
	}
	goDefaultEnvironments = map[string]string{
		"GOROOT":      "/opt/go",
		"GOPATH":      "/go",
		"GO111MODULE": "on",
		"PATH":        "${PATH}:${GOROOT}/bin:${GOPATH}/bin:" + usrLocalBinaryDir,
	}
	rustDefaultEnvironments = map[string]string{
		"RUST_HOME":   usrLocalLibDir + "/rust",
		"RUSTUP_HOME": "${RUST_HOME}/rustup",
		"CARGO_HOME":  "${RUST_HOME}/cargo",
		"PATH":        "${PATH}:${RUSTUP_HOME}/bin:${CARGO_HOME}/bin:" + usrLocalBinaryDir,
	}
	clangDefaultEnvironments = map[string]string{
		"CC":  "gcc",
		"CXX": "g++",
	}
	clangLTOEnvironments = map[string]string{
		"RUSTFLAGS": `"-Clinker=clang -Clink-arg=-fuse-ld=lld"`,
	}
	goInstallCommands = []string{
		"make " + goToolchainMakeArgs + " go/install",
		"make " + goToolchainMakeArgs + " go/download",
	}
	rustInstallCommands = []string{
		"make RUST_VERSION=\"${RUST_VERSION}\" rust/install",
	}
	goBuildCommands = []string{
		"make GOARCH=\"${TARGETARCH}\" GOOS=\"${TARGETOS}\" REPO=\"${ORG}/${REPO}\" NAME=\"${REPO}\" cmd/${PKG}/${APP_NAME}",
		"mv \"cmd/${PKG}/${APP_NAME}\" \"{{$.BinDir}}/${APP_NAME}\"",
	}
	goExampleBuildCommands = []string{
		"make GOARCH=\"${TARGETARCH}\" GOOS=\"${TARGETOS}\" REPO=\"${ORG}/${REPO}\" NAME=\"${REPO}\" ${PKG}/${APP_NAME}",
		"mv \"${PKG}/${APP_NAME}\" \"{{$.BinDir}}/${APP_NAME}\"",
	}
	rustBuildCommands = []string{
		"make rust/target/release/${APP_NAME}",
		"find rust/target/release/build -name libzvec_c_api.so -exec cp {} /usr/lib/libzvec_c_api.so \\;",
		"mv \"rust/target/release/${APP_NAME}\" \"{{$.BinDir}}/${APP_NAME}\"",
		"mkdir -p /usr/local/lib/vald",
		"ldconfig",
		"ldd {{$.BinDir}}/${APP_NAME} > /tmp/vald-runtime-libs",
		"! grep -q 'not found' /tmp/vald-runtime-libs",
		"awk '$2 == \"=>\" && $3 ~ /^\\// {print $3} $1 ~ /^\\// {print $1}' /tmp/vald-runtime-libs | sort -u | xargs -r -I {} cp -L {} /usr/local/lib/vald/",
		"cp -L \"$(awk '$1 ~ /^\\// {print $1; exit}' /tmp/vald-runtime-libs)\" /usr/local/lib/vald/ld.so",
		"rm -rf rust/target",
	}
	e2eBuildCommands = []string{
		"make GOARCH=\"${TARGETARCH}\" GOOS=\"${TARGETOS}\" REPO=\"${ORG}/${REPO}\" NAME=\"${REPO}\" ${PKG}/${APP_NAME}",
		"mv \"${PKG}/${APP_NAME}\" \"{{$.BinDir}}/${APP_NAME}\"",
	}

	defaultMounts = []string{
		"--mount=type=bind,target=.,rw",
		"--mount=type=tmpfs,target=/tmp",
		"--mount=type=cache,target=/var/lib/apt,sharing=locked,id=lib-${APP_NAME}-${TARGETARCH}",
		"--mount=type=cache,target=/var/cache/apt,sharing=locked,id=cache-${APP_NAME}-${TARGETARCH}",
	}
	goDefaultMounts = []string{
		"--mount=type=cache,target=\"${GOPATH}/pkg\",id=\"go-pkg-${TARGETARCH}\"",
		"--mount=type=cache,target=\"${HOME}/.cache/go-build\",id=\"go-build-${TARGETARCH}\"",
		"--mount=type=tmpfs,target=\"${GOPATH}/src\"",
	}

	clangBuildDeps = []string{
		"cmake",
		"g++",
		"gcc",
		"libssl-dev",
		"unzip",
	}
	ngtBuildDeps = []string{
		"liblapack-dev",
		"libomp-dev",
		"libopenblas-dev",
		"gfortran",
	}
	rustBuildDeps = []string{
		"pkgconf",
		"protobuf-compiler",
		"libprotobuf-dev",
	}
	clangLTOBuildDeps = []string{
		"clang",
		"lld",
		"llvm",
	}
	devContainerDeps = []string{
		"file",
		"gawk",
		"git-lfs",
		"gnupg2",
		"graphviz",
		"jq",
		"libaec-dev",
		"pigz",
		"sed",
		"zip",
	}

	devContainerPreprocess = []string{
		"make gopls/install",
		"update-ca-certificates",
		"make bun/install",
		"make GOARCH=${TARGETARCH} GOOS=${TARGETOS} deps GO_CLEAN_DEPS=false",
		"make GOARCH=${TARGETARCH} GOOS=${TARGETOS} golangci-lint/install",
		"make go/tools/install",
		"make cmake/install",
		"make hdf5/install",
		"make helm-docs/install",
		"make helm/install",
		"make k3d/install",
		"make kind/install",
		"make kubectl/install",
		"make kubelinter/install",
		"make kubeval/install",
		"make conflint/install",
		"make minikube/install",
		"make reviewdog/install",
		"make telepresence/install",
		"make yq/install",
		"make docker-cli/install",
	}
)

func appendM[K comparable](maps ...map[K]string) map[K]string {
	if len(maps) == 0 {
		return nil
	}
	result := maps[0]
	for _, m := range maps[1:] {
		for k, v := range m {
			ev, ok := result[k]
			if ok && !strings.Contains(v, ev) {
				v += ":" + ev
			}
			result[k] = v
		}
	}

	for k, v := range result {
		vs := strings.Split(v, ":")
		slices.Sort(vs)
		v = strings.Join(slices.Compact(vs), ":")
		if strings.Contains(v, "${PATH}:") {
			v = strings.TrimPrefix(strings.ReplaceAll(strings.ReplaceAll(v, "${PATH}", ""), "::", ":")+":${PATH}", ":")
		}
		if strings.Contains(v, ":unix") {
			v = "unix:" + strings.TrimSuffix(v, ":unix")
		}
		result[k] = v
	}
	return result
}

// extractVariables efficiently extracts variables from strings.
func extractVariables(value string) []string {
	var vars []string
	start := -1
	for i := 0; i < len(value); i++ {
		switch {
		case strings.HasPrefix(value[i:], "${"):
			start = i + 2
		case start != -1 && value[i] == '}':
			vars = append(vars, value[start:i])
			start = -1
		case value[i] == '$' && start == -1:
			end := variableNameEnd(value, i+1)
			vars = append(vars, value[i+1:end])
			i = end - 1
			start = -1
		}
	}
	return vars
}

func variableNameEnd(value string, start int) int {
	for start < len(value) && isVariableCharacter(value[start]) {
		start++
	}
	return start
}

func isVariableCharacter(char byte) bool {
	return ('a' <= char && char <= 'z') ||
		('A' <= char && char <= 'Z') ||
		('0' <= char && char <= '9') ||
		char == '_'
}

// topologicalSort sorts the elements topologically and ensures that equal-level nodes are sorted by name.
func topologicalSort(envMap map[string]string) []string {
	inDegree := make(map[string]int)         // Tracks the in-degree of each node
	graph := make(map[string][]string)       // Tracks the edges between nodes
	result := make([]string, 0, len(envMap)) // Result slice pre-allocated for efficiency

	gl := 0
	// Initialize the graph structure and in-degrees
	for key, value := range envMap {
		vars := extractVariables(value)
		for _, refKey := range vars {
			if refKey != key { // Prevent self-dependency
				graph[refKey] = append(graph[refKey], key)
				if len(graph[refKey]) > gl {
					gl = len(graph[refKey])
				}
				inDegree[key]++
			}
		}
	}

	// Initialize the queue with nodes having in-degree 0 (no dependencies)
	queue := make([]string, 0, len(envMap)-len(graph))
	for key := range envMap {
		if inDegree[key] == 0 {
			queue = append(queue, key)
		}
	}

	// Sort the initial queue to maintain lexicographical order for nodes with no dependencies
	slices.Sort(queue)

	// Preallocate a reusable slice for collecting new nodes
	newNodes := make([]string, 0, gl)
	// Topological sort process
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]

		// Append the result as `node=value`
		if value, exists := envMap[node]; exists {
			result = append(result, node+"="+value)
		}

		// Process all neighbors and decrement their in-degrees
		for _, neighbor := range graph[node] {
			inDegree[neighbor]--
			if inDegree[neighbor] == 0 {
				newNodes = append(newNodes, neighbor)
			}
		}

		// If new nodes were found, sort them and append to the queue
		if len(newNodes) > 0 {
			slices.Sort(newNodes) // Sort new nodes only once
			queue = append(queue, newNodes...)
			newNodes = newNodes[:0] // Reuse the slice by resetting it
		}
	}

	return result
}

func appendGoPullRequestPaths(rootDir string, data *Data) error {
	mainFile := file.Join(rootDir, "cmd", data.PackageDir, "main.go")
	if !file.Exists(mainFile) {
		return nil
	}
	ns, err := buildDependencyTree(rootDir, mainFile)
	if err != nil {
		return errors.Wrapf(err, "failed to build dependency tree for %s", mainFile)
	}
	pkgs := make([]string, 0, len(ns)+1)
	pkgs = append(pkgs, file.Join("cmd", data.PackageDir))
	for _, pnode := range ns {
		pkgs = append(pkgs, pnode.ToSlice()...)
	}
	slices.Sort(pkgs)
	pkgs = slices.Compact(pkgs)
	root, err := os.Getwd()
	if err != nil {
		root = os.Getenv("HOME")
	}
	if root != "" && !strings.HasSuffix(root, string(os.PathSeparator)) {
		root += string(os.PathSeparator)
	}
	// Trim the actual repository root first: a checkout nested under another
	// vald checkout (e.g. .../vdaas/vald/.claude/worktrees/x) would otherwise be
	// split at the outer "/vdaas/vald/" and leak the worktree path.
	rootPrefix := strings.TrimSuffix(rootDir, string(os.PathSeparator)) + string(os.PathSeparator)
	for i, pkg := range pkgs {
		const splitWord = "/" + repository + "/"
		pkg = file.Join(pkg, "*.go")
		pkg = strings.TrimPrefix(pkg, rootPrefix)
		index := strings.LastIndex(pkg, splitWord)
		if index != -1 {
			pkg = pkg[index+len(splitWord):]
		}
		if root != "" {
			pkg = strings.TrimPrefix(pkg, root)
		}
		pkgs[i] = pkg
	}
	data.PullRequestPaths = append(data.PullRequestPaths, pkgs...)
	return nil
}

func setPullRequestPaths(rootDir string, data *Data) error {
	switch data.ContainerType {
	case HelmOperator:
		data.PullRequestPaths = append(data.PullRequestPaths,
			chartPath, valuesPath, templatesPath, helmOperatorChartPath,
			helmOperatorValuesPath, helmOperatorTemplatesPath, operatorSDKVersionPath)
	case DevContainer:
		data.PullRequestPaths = append(data.PullRequestPaths,
			apisProtoPath, hackPath, goModPath, goSumPath, goVersionPath,
			trivyConfigPath)
	case Go:
		data.PullRequestPaths = append(data.PullRequestPaths,
			apisProtoPath, goModPath, goSumPath, goVersionPath,
			excludeTestFilesPath, excludeMockFilesPath)
		if err := appendGoPullRequestPaths(rootDir, data); err != nil {
			return err
		}
	case Rust:
		data.PullRequestPaths = append(data.PullRequestPaths,
			apisProtoPath, cargoLockPath, cargoTomlPath, rustBinAgentDirPath,
			rustNgtRsPath, rustNgtPath, rustProtoPath, rustVersionPath)
	case Other:
	}
	trivyIgnorePath := path.Join(trivyIgnoreDirPath, data.Name)
	if file.Exists(file.Join(rootDir, trivyIgnorePath)) {
		data.PullRequestPaths = append(data.PullRequestPaths, trivyIgnorePath)
	}
	if strings.EqualFold(data.Name, agentFaiss) || data.ContainerType == Rust {
		data.PullRequestPaths = append(data.PullRequestPaths, faissVersionPath)
	}
	if strings.EqualFold(data.Name, agentNGT) || data.ContainerType == Rust {
		data.PullRequestPaths = append(data.PullRequestPaths, ngtVersionPath)
	}
	if !data.AliasImage {
		data.PullRequestPaths = append(data.PullRequestPaths, makefilePath, makefileDirPath)
	}
	return nil
}

func generateWorkflow(
	ctx context.Context, rootDir, name, maintainer string, year int, data Data,
) error {
	data.Name = strings.TrimPrefix(name, vald+"-")
	if err := setPullRequestPaths(rootDir, &data); err != nil {
		return errors.Wrapf(err, "failed to resolve pull request paths for %s", data.Name)
	}
	if data.AliasImage {
		data.BuildPlatforms = multiPlatforms
	}
	data.Year = year
	data.Maintainer = maintainer

	log.Infof("Generating %s's workflow", data.Name)
	workflow := new(Workflow)
	err := yaml.Unmarshal(conv.Atob(`name: "Build docker image: `+data.Name+`"
on:
  schedule:
    - cron: "0 * * * *"
  push:
    branches:
      - "main"
      - "release/v*.*"
      - "!release/v*.*.*"
    tags:
      - "*.*.*"
      - "*.*.*-*"
      - "v*.*.*"
      - "v*.*.*-*"
  pull_request:
    paths:
      - ".github/actions/docker-build/action.yaml"
      - ".github/actions/prepare-docker-build/action.yaml"
      - ".github/workflows/_docker-image.yaml"
      - ".github/workflows/_docker-image-sign.yaml"
      - ".github/workflows/dockers-`+data.Name+`-image.yaml"
      - "dockers/`+data.PackageDir+`/Dockerfile"
      - "hack/docker/gen/main.go"
  pull_request_target:
    types: [opened, reopened, synchronize, labeled]
    paths: []

jobs:
  build:
    uses: "./.github/workflows/_docker-image.yaml"
    with:
      target: "`+data.Name+`"
      platforms: ""
`), &workflow)
	if err != nil {
		return errors.Wrap(err, "failed to decode YAML")
	}
	if !data.AliasImage {
		workflow.On.Schedule = nil
	}
	workflow.On.PullRequest.Paths = append(workflow.On.PullRequest.Paths, data.PullRequestPaths...)
	if strings.EqualFold(data.Name, exampleContainer) {
		workflow.On.PullRequest.Paths = slices.DeleteFunc(workflow.On.PullRequest.Paths, func(path string) bool {
			return strings.HasPrefix(path, "cmd") || strings.HasPrefix(path, "pkg")
		})
		workflow.On.PullRequest.Paths = append(workflow.On.PullRequest.Paths, data.PackageDir+"/**")
	}
	slices.Sort(workflow.On.PullRequest.Paths)
	workflow.On.PullRequest.Paths = slices.Compact(workflow.On.PullRequest.Paths)
	workflow.On.PullRequestTarget.Paths = workflow.On.PullRequest.Paths
	workflow.Jobs.Build.With.Platforms = data.BuildPlatforms
	workflow.Permissions = map[string]string{}
	workflow.Jobs.Build.Permissions = map[string]string{
		"contents":        "read",
		"security-events": "write",
	}
	//nolint:gosec // GitHub Actions expressions, not credential values.
	workflow.Jobs.Build.Secrets = map[string]string{
		"PACKAGE_USER": "${{ secrets.PACKAGE_USER }}", "PACKAGE_TOKEN": "${{ secrets.PACKAGE_TOKEN }}",
		"DOCKERHUB_USER": "${{ secrets.DOCKERHUB_USER }}", "DOCKERHUB_PASS": "${{ secrets.DOCKERHUB_PASS }}",
		"SLACK_NOTIFY_WEBHOOK_URL": "${{ secrets.SLACK_NOTIFY_WEBHOOK_URL }}",
	}
	workflow.Jobs.Attest = &Attest{
		If:    "!cancelled() && needs.build.outputs.merge_succeeded == 'true' && github.event_name == 'push' && startsWith(github.ref, 'refs/tags/')",
		Needs: []string{"build"},
		Uses:  "./.github/workflows/_docker-image-sign.yaml",
		Permissions: map[string]string{
			"contents":     "read",
			"id-token":     "write",
			"attestations": "write",
			"packages":     "write",
		},
		With: AttestWith{
			AlterImageName: "${{ needs.build.outputs.alter_image_name }}",
			ImageName:      "${{ needs.build.outputs.image_name }}",
			PrimaryTag:     "${{ needs.build.outputs.primary_tag }}",
		},
		//nolint:gosec // GitHub Actions expressions, not credential values.
		Secrets: map[string]string{
			"PACKAGE_USER":   "${{ secrets.PACKAGE_USER }}",
			"PACKAGE_TOKEN":  "${{ secrets.PACKAGE_TOKEN }}",
			"DOCKERHUB_USER": "${{ secrets.DOCKERHUB_USER }}",
			"DOCKERHUB_PASS": "${{ secrets.DOCKERHUB_PASS }}",
		},
	}
	workflowYAML, err := yaml.Marshal(workflow)
	if err != nil {
		return errors.Wrap(err, "failed to marshal workflow struct to YAML")
	}
	workflowYAML = conv.Atob(strings.Replace(string(workflowYAML), "\"on\":", "on:", 1))
	if len(header) > int(^uint(0)>>1)-len(workflowYAML) {
		return errors.New("size computation for allocation may overflow")
	}
	buf := bytes.NewBuffer(make([]byte, 0, len(header)+len(workflowYAML)))
	if err = license.Execute(buf, data); err != nil {
		return errors.Wrap(err, "failed to execute template")
	}
	buf.WriteString("\n")
	buf.Write(workflowYAML)
	fileName := file.Join(rootDir, ".github/workflows", "dockers-"+data.Name+"-image.yaml")
	if _, err = file.OverWriteFile(ctx, fileName, buf, fs.ModePerm); err != nil {
		return errors.Wrapf(err, "failed to writing workflow file for %s", fileName)
	}
	return nil
}

// shellStrictOpts returns the canonical shell option set shared with the Makefile
// (`SHELL_STRICT_OPTS`, the single source of truth for every shell this repository
// starts). The gen-dockerfile recipe exports it; the default keeps a standalone
// `go run hack/docker/gen/main.go` in sync with the Makefile value.
func shellStrictOpts() string {
	if opts := os.Getenv(shellStrictOptsKey); opts != "" {
		return opts
	}
	return defaultShellStrictOpts
}

func setContainerDefaults(data *Data, maintainer string, year int) {
	data.Maintainer = maintainer
	data.Year = year
	if data.BinDir == "" {
		data.BinDir = defaultBinaryDir
	}
	if data.RuntimeImage == "" {
		data.RuntimeImage = defaultRuntimeImage
	}
	if data.RuntimeTag == "" {
		data.RuntimeTag = defaultRuntimeTag
	}
	if data.BuilderImage == "" {
		data.BuilderImage = defaultBuilderImage
	}
	if data.BuilderTag == "" {
		data.BuilderTag = defaultBuilderTag
	}
	if data.RuntimeUser == "" {
		data.RuntimeUser = defaultRuntimeUser
	}
	if data.BuildUser == "" {
		data.BuildUser = defaultBuildUser
	}
	if data.BuildStageName == "" {
		data.BuildStageName = defaultBuildStageName
	}
	if data.Environments == nil {
		data.Environments = make(map[string]string, len(defaultEnvironments))
	}
	data.Environments = appendM(data.Environments, defaultEnvironments)
}

func setGoContainerBuild(rootDir string, data *Data) {
	data.Environments = appendM(data.Environments, goDefaultEnvironments)
	data.RootDir = goWorkdir
	commands := make([]string, 0, len(goInstallCommands)+len(data.Preprocess)+len(goBuildCommands))
	commands = append(commands, goInstallCommands...)
	commands = append(commands, data.Preprocess...)
	switch {
	case file.Exists(file.Join(rootDir, "cmd", data.PackageDir)):
		commands = append(commands, goBuildCommands...)
	case strings.HasPrefix(data.PackageDir, "example") && file.Exists(file.Join(rootDir, data.PackageDir)):
		commands = append(commands, goExampleBuildCommands...)
	case strings.HasPrefix(data.PackageDir, e2eV2TestPath+"/"+e2e) && file.Exists(file.Join(rootDir, data.PackageDir)):
		commands = append(commands, e2eBuildCommands...)
	}
	data.RunCommands = commands
	data.RunMounts = append(append(make([]string, 0, len(defaultMounts)+len(goDefaultMounts)), defaultMounts...), goDefaultMounts...)
}

func setContainerBuild(rootDir string, data *Data) {
	switch data.ContainerType {
	case Go:
		setGoContainerBuild(rootDir, data)
	case Rust:
		data.Environments = appendM(data.Environments, rustDefaultEnvironments, clangLTOEnvironments)
		data.RootDir = rustWorkdir
		data.RunCommands = append(
			append(append(make([]string, 0, len(rustInstallCommands)+len(data.Preprocess)+len(rustBuildCommands)), rustInstallCommands...), data.Preprocess...),
			rustBuildCommands...)
		data.RunMounts = defaultMounts
	case DevContainer:
		data.Environments = appendM(data.Environments, goDefaultEnvironments, rustDefaultEnvironments, clangDefaultEnvironments)
		data.RootDir = goWorkdir
		commands := make([]string, 0, len(goInstallCommands)+len(rustInstallCommands)+len(data.Preprocess)+1)
		commands = append(commands, goInstallCommands...)
		commands = append(commands, rustInstallCommands...)
		commands = append(commands, data.Preprocess...)
		commands = append(commands, "rm -rf {{.RootDir}}/${ORG}/${REPO}/*")
		data.RunCommands = commands
		data.RunMounts = append(append(make([]string, 0, len(defaultMounts)+len(goDefaultMounts)), defaultMounts...), goDefaultMounts...)
	case HelmOperator:
		data.Environments = appendM(data.Environments, goDefaultEnvironments)
		data.RootDir = goWorkdir
		data.RunCommands = append(append(make([]string, 0, len(goInstallCommands)+len(data.Preprocess)), goInstallCommands...), data.Preprocess...)
		data.RunMounts = append(append(make([]string, 0, len(defaultMounts)+len(goDefaultMounts)), defaultMounts...), goDefaultMounts...)
	case Other:
		data.RootDir = "${HOME}"
		data.Environments["ROOTDIR"] = rootDir
	}
	if strings.Contains(data.BuildUser, rootUser) {
		data.Environments["HOME"] = "/" + rootUser
		data.Environments["USER"] = rootUser
	} else {
		user, _, _ := strings.Cut(data.BuildUser, ":")
		data.Environments["HOME"] = "/home/" + user
		data.Environments["USER"] = user
	}
}

func generateDockerfile(
	ctx context.Context, rootDir, name, maintainer string, year int, data Data,
) error {
	setContainerDefaults(&data, maintainer, year)
	setContainerBuild(rootDir, &data)
	data.Environments["APP_NAME"] = data.AppName
	data.Environments["PKG"] = data.PackageDir
	data.EnvironmentsSlice = topologicalSort(data.Environments)
	data.ConfigExists = file.Exists(file.Join(rootDir, "cmd", data.PackageDir, "sample.yaml"))

	buf := bytes.NewBuffer(make([]byte, 0, 1024))
	log.Infof("Generating %s's Dockerfile", name)
	if err := docker.Execute(buf, data); err != nil {
		return errors.Wrap(err, "failed to execute Dockerfile template")
	}
	tpl := buf.String()
	buf.Reset()
	if err := template.Must(template.New("Dockerfile").Parse(tpl)).Execute(buf, data); err != nil {
		return errors.Wrap(err, "failed to execute rendered Dockerfile template")
	}
	buf.WriteString("\n")
	fileName := file.Join(rootDir, "dockers", data.PackageDir, "Dockerfile")
	if _, err := file.OverWriteFile(ctx, fileName, buf, fs.ModePerm); err != nil {
		return errors.Wrapf(err, "failed to writing Dockerfile for %s", fileName)
	}
	return nil
}

func main() {
	log.Init()
	if err := run(); err != nil {
		log.Error(err)
		os.Exit(1)
	}
}

// ubuntuVersion is the builder base image tag; it comes from versions/UBUNTU_VERSION
// (loadVersions) and falls back to defaultUbuntuVersion for standalone runs.
var ubuntuVersion = defaultUbuntuVersion

// operatorSDKVersion comes from versions/OPERATOR_SDK_VERSION (loadVersions).
var operatorSDKVersion = defaultOperatorSDKVersion

// buildkitVersion and syftScannerVersion are pinned (never master/edge) and
// bumped by `make update/buildkit update/buildkit-syft-scanner` via versions/.
var buildkitVersion, syftScannerVersion string

// externalImageDigests pins external base images by immutable manifest digest
// for reproducible builds and OpenSSF Scorecard Pinned-Dependencies compliance.
// Internal Vald buildbase images (:nightly) remain tag-referenced intentionally.
var externalImageDigests = map[string]string{
	// renovate: datasource=docker depName=gcr.io/distroless/static versioning=docker
	"gcr.io/distroless/static:nonroot": "sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5",
	// renovate: datasource=docker depName=gcr.io/distroless/cc-debian12 versioning=docker
	"gcr.io/distroless/cc-debian12:nonroot": "sha256:9dac0a79194e45a7da0158a9c6da57b217585af0786db3845d1f0ec1a0dd182f",
	// renovate: datasource=docker depName=ubuntu versioning=ubuntu
	"ubuntu:24.04": "sha256:562111b88caa79c71391c0c4d3c2114a7d5c35915c20561fd893cb1e07929e6b",
	// renovate: datasource=docker depName=moby/buildkit versioning=semver
	"moby/buildkit:v0.35.1": "sha256:baf6138eb8c37644800c7c913fba051e840ebb9ba13eaf92d92ef9a1712d0b4c",
	// renovate: datasource=docker depName=docker/buildkit-syft-scanner versioning=semver
	"docker/buildkit-syft-scanner:1.13.0": "sha256:a190379321cf51fba8c284a1834555b55e7bf58d577d574db23370461defc430",
	// renovate: datasource=docker depName=tonistiigi/binfmt versioning=docker
	"tonistiigi/binfmt:master": "sha256:de293ee92375004d4b785bf906f563ea0e122354f7c2366aebfee55766093d69",
	// renovate: datasource=docker depName=quay.io/operator-framework/helm-operator versioning=semver
	"quay.io/operator-framework/helm-operator:v1.42": "sha256:80e0787ff36e85129d7983dc219736ba8a61e69857fbe46ec7389fddcbbf92f1",
}

func pinImageRef(ref string) string {
	if digest, ok := externalImageDigests[ref]; ok && digest != "" {
		return ref + "@" + digest
	}
	if !strings.HasPrefix(ref, "ghcr.io/vdaas/vald/") {
		log.Warnf("external image %q is not pinned in externalImageDigests; update hack/docker/gen/main.go", ref)
	}
	return ref
}

func pinExtraImageRef(spec string) string {
	ref, rest, hasStage := strings.Cut(spec, " ")
	resolved := strings.ReplaceAll(ref, "${OPERATOR_SDK_VERSION}", operatorSDKVersion)
	if digest, ok := externalImageDigests[resolved]; ok && digest != "" {
		if hasStage {
			return resolved + "@" + digest + " " + rest
		}
		return resolved + "@" + digest
	}
	if !strings.HasPrefix(resolved, "ghcr.io/vdaas/vald/") {
		log.Warnf("external extra image %q is not pinned in externalImageDigests; update hack/docker/gen/main.go", resolved)
	}
	return spec
}

func loadVersions(rootDir string) error {
	for name, v := range map[string]*string{
		"BUILDKIT_VERSION":              &buildkitVersion,
		"BUILDKIT_SYFT_SCANNER_VERSION": &syftScannerVersion,
		"UBUNTU_VERSION":                &ubuntuVersion,
		"OPERATOR_SDK_VERSION":          &operatorSDKVersion,
	} {
		b, err := file.ReadFile(file.Join(rootDir, "versions", name))
		if err != nil {
			if name == ubuntuVersionPathName || name == operatorSDKVersionPathName {
				// keep fallback defaults for standalone test runs without versions files.
				continue
			}
			return errors.Wrapf(err, "failed to read versions/%s", name)
		}
		if *v = strings.TrimSpace(conv.Btoa(b)); *v == "" {
			return errors.Errorf("versions/%s is empty", name)
		}
	}
	return nil
}

func run() error {
	if len(os.Args) < minimumArgumentLength {
		return errors.New("invalid argument")
	}
	if err := loadVersions(os.Args[1]); err != nil {
		return err
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT,
		syscall.SIGQUIT,
		syscall.SIGHUP,
		syscall.SIGALRM,
		syscall.SIGKILL,
		syscall.SIGTERM)
	defer cancel()

	maintainer := os.Getenv(maintainerKey)
	if maintainer == "" {
		maintainer = defaultMaintainer
	}
	var year int
	if yearString := os.Getenv(yearKey); yearString == "" {
		year = time.Now().Year()
	} else {
		y, err := time.Parse("2006", yearString)
		if err != nil {
			return err
		}
		year = y.Year()
	}
	eg, egctx := errgroup.New(ctx)
	for n, d := range map[string]Data{
		vald + "-" + agentNGT: {
			AppName:    "ngt",
			PackageDir: agent + "/core/ngt",
			// RuntimeImage:  "gcr.io/distroless/cc-debian12",
			// clang/lld/llvm (clangLTOBuildDeps) so CC auto-detect builds the
			// agent with clang + ThinLTO + lld, statically linked against LLVM
			// libomp. This is safe once -ffast-math is off the link line (its
			// crtfastmath.o constructor, not the toolchain, was what crashed
			// the static binary at startup); libomp-dev in ngtBuildDeps lets
			// NGT's FindOpenMP resolve -lomp for the clang build.
			ExtraPackages: append(clangBuildDeps,
				append(ngtBuildDeps, clangLTOBuildDeps...)...),
			Preprocess: []string{ngtPreprocess},
		},
		vald + "-" + agentFaiss: {
			AppName:    "faiss",
			PackageDir: agent + "/core/faiss",
			// RuntimeImage:  "gcr.io/distroless/cc-debian12",
			ExtraPackages: append(clangBuildDeps,
				append(ngtBuildDeps, clangLTOBuildDeps...)...),
			Preprocess: []string{faissPreprocess},
		},
		vald + "-" + agent: {
			AppName:       agent,
			PackageDir:    agent + "/core/" + agent,
			ContainerType: Rust,
			RuntimeImage:  "gcr.io/distroless/cc-debian12",
			ExtraPackages: append(clangBuildDeps,
				append(ngtBuildDeps,
					append(rustBuildDeps, clangLTOBuildDeps...)...)...),
			Preprocess: []string{
				ngtClangLTOPreprocess,
				faissPreprocess,
			},
			// Bundle the loader with its complete dependency closure so the
			// Rust agent and BLAS use the builder's matching glibc at runtime.
			StageFiles: []string{"/usr/local/lib/vald"},
			Entrypoints: []string{
				"/usr/local/lib/vald/ld.so", "--library-path", "/usr/local/lib/vald",
				"{{$.BinDir}}/{{.AppName}}",
			},
		},
		vald + "-" + agentSidecar: {
			AppName:    "sidecar",
			PackageDir: "agent/sidecar",
		},
		vald + "-" + discovererK8s: {
			AppName:    "discoverer",
			PackageDir: "discoverer/k8s",
		},
		vald + "-" + gatewayLb: {
			AppName:    "lb",
			PackageDir: "gateway/lb",
		},
		vald + "-" + gatewayFilter: {
			AppName:    "filter",
			PackageDir: "gateway/filter",
		},
		vald + "-" + gatewayMirror: {
			AppName:    "mirror",
			PackageDir: "gateway/mirror",
		},
		vald + "-" + managerIndex: {
			AppName:    "index",
			PackageDir: "manager/index",
		},
		vald + "-" + indexCorrection: {
			AppName:    "index-correction",
			PackageDir: "index/job/correction",
		},
		vald + "-" + indexCreation: {
			AppName:    "index-creation",
			PackageDir: "index/job/creation",
		},
		vald + "-" + indexSave: {
			AppName:    "index-save",
			PackageDir: "index/job/save",
		},
		vald + "-" + indexDeletion: {
			AppName:    "index-deletion",
			PackageDir: "index/job/deletion",
		},
		vald + "-index-exportation": {
			AppName:    "index-exportation",
			PackageDir: "index/job/exportation",
		},
		vald + "-" + readreplicaRotate: {
			AppName:    readreplicaRotate,
			PackageDir: "index/job/readreplica/rotate",
		},
		vald + "-" + indexOperator: {
			AppName:    indexOperator,
			PackageDir: "index/operator",
		},
		vald + "-operator": {
			AppName:    vald + "-operator",
			PackageDir: "operator/vald",
		},
		vald + "-" + benchJob: {
			AppName:       "job",
			PackageDir:    "tools/benchmark/job",
			ExtraPackages: append(clangBuildDeps, "libaec-dev"),
			Preprocess: []string{
				"make hdf5/install",
			},
		},
		vald + "-" + benchOperator: {
			AppName:    "operator",
			PackageDir: "operator/benchmark",
		},
		vald + "-" + helmOperator: {
			AppName:       "helm-operator",
			PackageDir:    "operator/helm",
			ContainerType: HelmOperator,
			ExtraCopies: []string{
				"--from=operator " + usrLocalBinaryDir + "/${APP_NAME} {{$.BinDir}}/${APP_NAME}",
			},
			ExtraImages: []string{
				"quay.io/operator-framework/helm-operator:" + operatorSDKVersion + " AS operator",
			},
			ExtraPackages: []string{"upx"},
			Preprocess: []string{
				"mkdir -p " + helmOperatorChartsDir,
				`{ \
        echo "---"; \
        echo "- version: v1"; \
        echo "  group: vald.vdaas.org"; \
        echo "  kind: ValdRelease"; \
        echo "  chart: ` + helmOperatorChartsDir + `/` + vald + `"; \
        echo "- version: v1"; \
        echo "  group: vald.vdaas.org"; \
        echo "  kind: ValdHelmOperatorRelease"; \
        echo "  chart: ` + helmOperatorChartsDir + `/` + vald + `-helm-operator"; \
    } > ` + helmOperatorWatchFile,
				"make GOARCH=${TARGETARCH} GOOS=${TARGETOS} helm/schema/" + vald,
				"make GOARCH=${TARGETARCH} GOOS=${TARGETOS} helm/schema/operator/helm",
				"cp -r " + chartsValdPath + " " + helmOperatorChartsDir + "/" + vald,
				"cp -r " + helmOperatorPath + " " + helmOperatorChartsDir + "/" + vald + "-helm-operator",
				"upx \"{{$.BinDir}}/${APP_NAME}\"",
			},
			StageFiles: []string{
				helmOperatorWatchFile,
				helmOperatorChartsDir + "/" + vald,
				helmOperatorChartsDir + "/" + vald + "-helm-operator",
			},
			Entrypoints: []string{"{{$.BinDir}}/{{.AppName}}", "run", "--watches-file=" + helmOperatorWatchFile},
		},
		vald + "-" + devContainer: {
			AppName:       devContainer,
			BuilderImage:  "ubuntu",
			BuilderTag:    ubuntuVersion,
			BuildUser:     defaultBuildUser,
			RuntimeUser:   defaultBuildUser,
			ContainerType: DevContainer,
			PackageDir:    "dev",
			ExtraPackages: append([]string{"sudo"}, append(clangBuildDeps,
				append(ngtBuildDeps,
					append(rustBuildDeps,
						devContainerDeps...)...)...)...),
			Preprocess: append(devContainerPreprocess,
				ngtPreprocess,
				faissPreprocess,
				usearchPreprocess),
		},
		vald + "-" + exampleContainer: {
			AppName:       "client",
			PackageDir:    "example/client",
			ExtraPackages: append(clangBuildDeps, "libaec-dev"),
			Preprocess: []string{
				"make hdf5/install",
			},
		},
		vald + "-" + e2e: {
			AppName:       e2e,
			PackageDir:    e2eV2TestPath + "/" + e2e,
			ExtraPackages: append(clangBuildDeps, "libaec-dev"),
			Preprocess: []string{
				"make hdf5/install",
			},
		},
		vald + "-" + buildbase: {
			AppName:       buildbase,
			AliasImage:    true,
			ContainerType: Other,
			PackageDir:    buildbase,
			BuilderImage:  "ubuntu",
			BuilderTag:    ubuntuVersion,
		},
		vald + "-" + buildkit: {
			AppName:       buildkit,
			AliasImage:    true,
			ContainerType: Other,
			PackageDir:    buildkit,
			BuilderImage:  "moby/" + buildkit,
			BuilderTag:    "v" + buildkitVersion,
			// Apply the Alpine security updates the upstream image may lag
			// (e.g. openssh CVE-2026-123158 in v0.34.2 on Alpine 3.23.7).
			AliasRunCommands: []string{"apk upgrade --no-cache"},
		},
		vald + "-" + binfmt: {
			AppName:       binfmt,
			AliasImage:    true,
			ContainerType: Other,
			PackageDir:    binfmt,
			BuilderImage:  "tonistiigi/" + binfmt,
			BuilderTag:    "master",
		},
		vald + "-" + buildkitSyftScanner: {
			AppName:        "scanner",
			AliasImage:     true,
			ContainerType:  Other,
			PackageDir:     buildkit + "/syft/scanner",
			BuilderImage:   "docker/" + buildkitSyftScanner,
			BuilderTag:     syftScannerVersion,
			BuildStageName: "scanner",
		},
	} {
		name := n
		data := d

		eg.Go(safety.RecoverFunc(func() error {
			data.Name = strings.TrimPrefix(name, vald+"-")
			switch data.ContainerType {
			case HelmOperator:
				data.PullRequestPaths = append(
					data.PullRequestPaths,
					chartPath,
					valuesPath,
					templatesPath,
					helmOperatorChartPath,
					helmOperatorValuesPath,
					helmOperatorTemplatesPath,
					operatorSDKVersionPath,
				)
			case DevContainer:
				data.PullRequestPaths = append(
					data.PullRequestPaths,
					apisProtoPath,
					hackPath,
					goModPath,
					goSumPath,
					goVersionPath,
				)
			case Go:
				data.PullRequestPaths = append(
					data.PullRequestPaths,
					apisProtoPath,
					goModPath,
					goSumPath,
					goVersionPath,
					excludeTestFilesPath,
					excludeMockFilesPath,
				)
				mainFile := file.Join(os.Args[1], "cmd", data.PackageDir, "main.go")
				if file.Exists(mainFile) {
					ns, err := buildDependencyTree(os.Args[1], mainFile)
					if err != nil {
						log.Error(err)
					}
					pkgs := make([]string, 0, len(ns)+1)
					pkgs = append(pkgs, file.Join("cmd", data.PackageDir))
					for _, pnode := range ns {
						pkgs = append(pkgs, pnode.ToSlice()...)
					}
					slices.Sort(pkgs)
					pkgs = slices.Compact(pkgs)
					root, err := os.Getwd()
					if err != nil {
						root = os.Getenv("HOME")
					}
					if root != "" && !strings.HasSuffix(root, string(os.PathSeparator)) {
						root += string(os.PathSeparator)
					}
					for i, pkg := range pkgs {
						const splitWord = "/" + repository + "/"
						pkg = file.Join(pkg, "*.go")
						index := strings.LastIndex(pkg, splitWord)
						if index != -1 {
							pkg = pkg[index+len(splitWord):]
						}
						if root != "" {
							pkg = strings.TrimPrefix(pkg, root)
						}
						pkgs[i] = pkg
					}
					data.PullRequestPaths = append(data.PullRequestPaths, pkgs...)
				}
			case Rust:
				data.PullRequestPaths = append(
					data.PullRequestPaths,
					apisProtoPath,
					cargoLockPath,
					cargoTomlPath,
					rustBinAgentDirPath,
					rustNgtRsPath,
					rustNgtPath,
					rustProtoPath,
					rustZVecPath,
					rustVersionPath,
				)
			}
			if strings.EqualFold(data.Name, agentFaiss) || data.ContainerType == Rust {
				data.PullRequestPaths = append(data.PullRequestPaths, faissVersionPath)
			}
			if strings.EqualFold(data.Name, agentNGT) || data.ContainerType == Rust {
				data.PullRequestPaths = append(data.PullRequestPaths, ngtVersionPath)
			}

			if !data.AliasImage {
				data.PullRequestPaths = append(data.PullRequestPaths, makefilePath, makefileDirPath)
			}

			if data.AliasImage {
				data.BuildPlatforms = multiPlatforms
			}

			data.Year = year
			if maintainer := os.Getenv(maintainerKey); maintainer != "" {
				data.Maintainer = maintainer
			} else {
				data.Maintainer = defaultMaintainer
			}

			log.Infof("Generating %s's workflow", data.Name)
			workflow := new(Workflow)
			err := yaml.Unmarshal(conv.Atob(`name: "Build docker image: `+data.Name+`"
on:
  schedule:
    - cron: "0 * * * *"
  push:
    branches:
      - "main"
      - "release/v*.*"
      - "!release/v*.*.*"
    tags:
      - "*.*.*"
      - "*.*.*-*"
      - "v*.*.*"
      - "v*.*.*-*"
  pull_request:
    paths:
      - ".github/actions/docker-build/action.yaml"
      - ".github/actions/prepare-docker-build/action.yaml"
      - ".github/workflows/_docker-image.yaml"
      - ".github/workflows/dockers-`+data.Name+`-image.yaml"
      - "dockers/`+data.PackageDir+`/Dockerfile"
      - "hack/docker/gen/main.go"
  pull_request_target:
    types: [opened, reopened, synchronize, labeled]
    paths: []

jobs:
  build:
    uses: "./.github/workflows/_docker-image.yaml"
    with:
      target: "`+data.Name+`"
      platforms: ""
`), &workflow)
			if err != nil {
				return errors.Wrap(err, "failed to decode YAML")
			}

			if !data.AliasImage {
				workflow.On.Schedule = nil
			}
			workflow.On.PullRequest.Paths = append(workflow.On.PullRequest.Paths, data.PullRequestPaths...)
			if strings.EqualFold(data.Name, exampleContainer) {
				workflow.On.PullRequest.Paths = slices.DeleteFunc(workflow.On.PullRequest.Paths, func(path string) bool {
					return strings.HasPrefix(path, "cmd") || strings.HasPrefix(path, "pkg")
				})
				workflow.On.PullRequest.Paths = append(workflow.On.PullRequest.Paths, data.PackageDir+"/**")
			}
			slices.Sort(workflow.On.PullRequest.Paths)
			workflow.On.PullRequest.Paths = slices.Compact(workflow.On.PullRequest.Paths)

			workflow.On.PullRequestTarget.Paths = workflow.On.PullRequest.Paths
			workflow.Jobs.Build.With.Platforms = data.BuildPlatforms

			workflow.Jobs.Build.Permissions = map[string]string{
				"contents":        "read",
				"security-events": "write",
			}

			workflow.Jobs.Build.Secrets = map[string]string{
				"PACKAGE_USER":             "${{ secrets.PACKAGE_USER }}",
				"PACKAGE_TOKEN":            "${{ secrets.PACKAGE_TOKEN }}",
				"DOCKERHUB_USER":           "${{ secrets.DOCKERHUB_USER }}",
				"DOCKERHUB_PASS":           "${{ secrets.DOCKERHUB_PASS }}",
				"SLACK_NOTIFY_WEBHOOK_URL": "${{ secrets.SLACK_NOTIFY_WEBHOOK_URL }}",
			}

			workflowYamlTmp, err := yaml.Marshal(workflow)
			if err != nil {
				return errors.Wrap(err, "failed to marshal workflow struct to YAML")
			}

			// remove the double quotation marks from the generated key "on": (note that the word "on" is a reserved word in sigs.k8s.io/yaml)
			workflowYaml := strings.Replace(string(workflowYamlTmp), "\"on\":", "on:", 1)

			if len(header) > (int(^uint(0)>>1) - len(workflowYaml)) {
				return errors.New("size computation for allocation may overflow")
			}
			totalLen := len(header) + len(workflowYaml)

			buf := bytes.NewBuffer(make([]byte, 0, totalLen))
			err = license.Execute(buf, data)
			if err != nil {
				return errors.Wrap(err, "failed to execute template")
			}
			// A bare LF here: CRLF would poison every generated workflow with
			// carriage returns that git then has to normalize on checkin.
			buf.WriteString("\n")
			buf.WriteString(workflowYaml)
			fileName := file.Join(os.Args[1], ".github/workflows", "dockers-"+data.Name+"-image.yaml")
			_, err = file.OverWriteFile(egctx, fileName, buf, fs.ModePerm)
			if err != nil {
				return errors.Wrapf(err, "failed to writing workflow file for %s", fileName)
			}
			return nil
		}))

		eg.Go(safety.RecoverFunc(func() error {
			return generateDockerfile(egctx, os.Args[1], name, maintainer, year, data)
		}))
	}
	return eg.Wait()
}

// PackageNode represents a node in the dependency tree.
type PackageNode struct {
	Name    string
	Imports []*PackageNode
}

// ToSlice traverses the dependency tree and returns all dependencies as a slice.
// Nodes are shared between parents (the tree is a DAG), so each node is visited only once.
func (n PackageNode) ToSlice() (pkgs []string) {
	return n.appendTo(nil, make(map[string]struct{}))
}

func (n PackageNode) appendTo(pkgs []string, seen map[string]struct{}) []string {
	if _, ok := seen[n.Name]; ok {
		return pkgs
	}
	seen[n.Name] = struct{}{}
	if n.Name != "command-line-arguments" {
		pkgs = append(pkgs, n.Name)
	}
	for _, node := range n.Imports {
		pkgs = node.appendTo(pkgs, seen)
	}
	return pkgs
}

// String returns string of the dependency tree in a readable format.
func (n PackageNode) String() string {
	return n.render(0)
}

func (n PackageNode) render(depth int) (tree string) {
	tree = fmt.Sprintf("%s- %s\n", strings.Repeat("  ", depth), n.Name)
	for _, node := range n.Imports {
		tree += node.render(depth + 1)
	}
	return tree
}

// processDependencies processes package dependencies while avoiding duplicate processing.
func processDependencies(pkg *packages.Package, checkList map[string]*PackageNode) *PackageNode {
	if !strings.Contains(pkg.PkgPath, repository) && pkg.Name != "main" {
		return nil
	}
	if node, exists := checkList[pkg.PkgPath]; exists {
		return node
	}

	node := &PackageNode{Name: pkg.PkgPath}
	checkList[pkg.PkgPath] = node
	for _, imp := range pkg.Imports {
		if !strings.Contains(imp.PkgPath, repository) {
			continue
		}
		if child, exists := checkList[imp.PkgPath]; exists {
			node.Imports = append(node.Imports, child)
			continue
		}
		child := processDependencies(imp, checkList)
		if child != nil {
			node.Imports = append(node.Imports, child)
		}
	}

	return node
}

// checkLoadedPackages reports what packages.Load does not return as an error.
// For a .go file pattern a failing `go list` is not an error: Load returns no package at all.
// Load and import errors are recorded in Package.Errors instead. Only the entry packages and the
// packages of this repository are checked, because the dependency tree is built from them alone.
func checkLoadedPackages(entryFile string, pkgs []*packages.Package) error {
	if len(pkgs) == 0 {
		return errors.Errorf("no package loaded for %s", entryFile)
	}
	var errs []error
	packages.Visit(pkgs, nil, func(pkg *packages.Package) {
		if !slices.Contains(pkgs, pkg) && !strings.Contains(pkg.PkgPath, repository) {
			return
		}
		for _, perr := range pkg.Errors {
			errs = append(errs, errors.Errorf("%s: %s", pkg.PkgPath, perr.Error()))
		}
	})
	return errors.Join(errs...)
}

// buildDependencyTree constructs a dependency tree for multiple entry packages.
func buildDependencyTree(rootDir, entryFile string) ([]*PackageNode, error) {
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedImports | packages.NeedDeps,
		Dir:  rootDir,
	}

	// Use entry file (e.g., main.go) as the root for analysis.
	pkgs, err := packages.Load(cfg, entryFile)
	if err != nil {
		return nil, err
	}
	if err := checkLoadedPackages(entryFile, pkgs); err != nil {
		return nil, err
	}

	checkList := make(map[string]*PackageNode, len(pkgs)) // Tracks processed packages
	// Process all entry packages
	var roots []*PackageNode
	for _, pkg := range pkgs {
		root := processDependencies(pkg, checkList)
		if root != nil {
			roots = append(roots, root)
		}
	}

	return roots, nil
}
