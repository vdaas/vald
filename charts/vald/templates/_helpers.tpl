{{/* vim: set filetype=mustache: */}}
{{/*
Expand the name of the chart.
*/}}
{{- define "vald.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/*
Create a default fully qualified app name.
We truncate at 63 chars because some Kubernetes name fields are limited to this (by the DNS naming spec).
If release name contains chart name it will be used as a full name.
*/}}
{{- define "vald.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- $name := default .Chart.Name .Values.nameOverride -}}
{{- if contains $name .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
Create a envkey for read replica target id.
We truncate at 63 chars because some Kubernetes name fields are limited to this (by the DNS naming spec).
If release name contains chart name it will be used as a full name.
*/}}
{{- define "vald.target_read_replica_envkey" -}}
{{- if .Values.fullnameOverride -}}
{{- printf "%s_%s" "TARGET_READREPLICA_ID" .Values.fullnameOverride  | upper | replace "-" "_" | trunc 63 -}}
{{- else -}}
{{- printf "%s_%s_%s_%s" "TARGET_READREPLICA_ID" .Release.Name .Release.Namespace .Chart.Name | upper | replace "-" "_" | trunc 63 -}}
{{- end -}}
{{- end -}}

{{/*
Create chart name and version as used by the chart label.
*/}}
{{- define "vald.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/*
Common labels
*/}}
{{- define "vald.labels" -}}
app: {{ .Values.name }}
app.kubernetes.io/name: {{ include "vald.name" .default }}
helm.sh/chart: {{ include "vald.chart" .default }}
app.kubernetes.io/managed-by: {{ .default.Release.Service }}
app.kubernetes.io/instance: {{ .default.Release.Name }}
app.kubernetes.io/component: {{ .Values.name }}
{{- if .default.Chart.AppVersion }}
app.kubernetes.io/version: {{ .default.Chart.AppVersion | quote }}
{{- else }}
app.kubernetes.io/version: {{ .default.Chart.Version }}
{{- end }}
{{- end -}}

{{/*
joinListWithSpace
*/}}
{{- define "vald.utils.joinListWithSpace" -}}
{{- $local := dict "first" true -}}
{{- range $k, $v := . -}}{{- if not $local.first -}}{{- " " -}}{{- end -}}{{- $v -}}{{- $_ := set $local "first" false -}}{{- end -}}
{{- end -}}

{{/*
joinListWithComma
*/}}
{{- define "vald.utils.joinListWithComma" -}}
{{- $local := dict "first" true -}}
{{- range $k, $v := . -}}{{- if not $local.first -}},{{- end -}}{{- $v -}}{{- $_ := set $local "first" false -}}{{- end -}}
{{- end -}}

{{/*
logging settings
*/}}
{{- define "vald.logging"}}
{{- if .Values -}}
logger: {{ default .default.logger .Values.logger | quote }}
level: {{ default .default.level .Values.level | quote }}
format: {{ default .default.format .Values.format | quote }}
{{- else }}
{{- toYaml .default }}
{{- end }}
{{- end -}}

{{/*
The Rust Zvec agent serves gRPC without the Go agents' HTTP health servers.
*/}}
{{- define "vald.agentContainerPorts" -}}
{{- if eq (lower .algorithm) "zvec" -}}
{{- $config := include "vald.containerPorts" . | fromYaml -}}
{{- range $name := list "livenessProbe" "readinessProbe" "startupProbe" -}}
{{- if hasKey $config $name -}}
{{- $probe := index $config $name -}}
{{- $_ := unset $probe "httpGet" -}}
{{- $_ := set $probe "tcpSocket" (dict "port" "grpc") -}}
{{- end -}}
{{- end -}}
{{- toYaml $config -}}
{{- else -}}
{{- include "vald.containerPorts" . -}}
{{- end -}}
{{- end -}}

{{/*
Container ports
*/}}
{{- define "vald.containerPorts" -}}
{{- $livenessEnabled := .default.healths.liveness.enabled }}
{{- if hasKey .Values.healths.liveness "enabled" }}
{{- $livenessEnabled = .Values.healths.liveness.enabled }}
{{- end }}
{{- $startupEnabled := .default.healths.startup.enabled }}
{{- if hasKey .Values.healths.startup "enabled" }}
{{- $startupEnabled = .Values.healths.startup.enabled }}
{{- end }}
{{- if $livenessEnabled }}
livenessProbe:
  {{- if .Values.healths.liveness.livenessProbe }}
  httpGet:
    {{- if .Values.healths.liveness.livenessProbe.httpGet }}
    path: {{ default .default.healths.liveness.livenessProbe.httpGet.path .Values.healths.liveness.livenessProbe.httpGet.path }}
    port: {{ default .default.healths.liveness.livenessProbe.httpGet.port .Values.healths.liveness.livenessProbe.httpGet.port }}
    scheme: {{ default .default.healths.liveness.livenessProbe.httpGet.scheme .Values.healths.liveness.livenessProbe.httpGet.scheme }}
    {{- else }}
    {{- toYaml .default.healths.liveness.livenessProbe.httpGet | nindent 4 }}
    {{- end }}
  {{- if not $startupEnabled }}
  initialDelaySeconds: {{ default .default.healths.liveness.livenessProbe.initialDelaySeconds .Values.healths.liveness.livenessProbe.initialDelaySeconds }}
  {{- end }}
  timeoutSeconds: {{ default .default.healths.liveness.livenessProbe.timeoutSeconds .Values.healths.liveness.livenessProbe.timeoutSeconds }}
  successThreshold: {{ default .default.healths.liveness.livenessProbe.successThreshold .Values.healths.liveness.livenessProbe.successThreshold }}
  failureThreshold: {{ default .default.healths.liveness.livenessProbe.failureThreshold .Values.healths.liveness.livenessProbe.failureThreshold }}
  periodSeconds: {{ default .default.healths.liveness.livenessProbe.periodSeconds .Values.healths.liveness.livenessProbe.periodSeconds }}
  {{- else }}
  {{- toYaml .default.healths.liveness.livenessProbe | nindent 2 }}
  {{- end }}
{{- end }}
{{- $readinessEnabled := .default.healths.readiness.enabled }}
{{- if hasKey .Values.healths.readiness "enabled" }}
{{- $readinessEnabled = .Values.healths.readiness.enabled }}
{{- end }}
{{- if $readinessEnabled }}
readinessProbe:
  {{- if .Values.healths.readiness.readinessProbe }}
  httpGet:
    {{- if .Values.healths.readiness.readinessProbe.httpGet }}
    path: {{ default .default.healths.readiness.readinessProbe.httpGet.path .Values.healths.readiness.readinessProbe.httpGet.path }}
    port: {{ default .default.healths.readiness.readinessProbe.httpGet.port .Values.healths.readiness.readinessProbe.httpGet.port }}
    scheme: {{ default .default.healths.readiness.readinessProbe.httpGet.scheme .Values.healths.readiness.readinessProbe.httpGet.scheme }}
    {{- else }}
    {{- toYaml .default.healths.readiness.readinessProbe.httpGet | nindent 4 }}
    {{- end }}
  initialDelaySeconds: {{ default .default.healths.readiness.readinessProbe.initialDelaySeconds .Values.healths.readiness.readinessProbe.initialDelaySeconds }}
  timeoutSeconds: {{ default .default.healths.readiness.readinessProbe.timeoutSeconds .Values.healths.readiness.readinessProbe.timeoutSeconds }}
  successThreshold: {{ default .default.healths.readiness.readinessProbe.successThreshold .Values.healths.readiness.readinessProbe.successThreshold }}
  failureThreshold: {{ default .default.healths.readiness.readinessProbe.failureThreshold .Values.healths.readiness.readinessProbe.failureThreshold }}
  periodSeconds: {{ default .default.healths.readiness.readinessProbe.periodSeconds .Values.healths.readiness.readinessProbe.periodSeconds }}
  {{- else }}
  {{- toYaml .default.healths.readiness.readinessProbe | nindent 2 }}
  {{- end }}
{{- end }}
{{- if $startupEnabled }}
startupProbe:
  {{- if .Values.healths.startup.startupProbe }}
  httpGet:
    {{- if .Values.healths.startup.startupProbe.httpGet }}
    path: {{ default .default.healths.startup.startupProbe.httpGet.path .Values.healths.startup.startupProbe.httpGet.path }}
    port: {{ default .default.healths.startup.startupProbe.httpGet.port .Values.healths.startup.startupProbe.httpGet.port }}
    scheme: {{ default .default.healths.startup.startupProbe.httpGet.scheme .Values.healths.startup.startupProbe.httpGet.scheme }}
    {{- else }}
    {{- toYaml .default.healths.startup.startupProbe.httpGet | nindent 4 }}
    {{- end }}
  initialDelaySeconds: {{ default .default.healths.startup.startupProbe.initialDelaySeconds .Values.healths.startup.startupProbe.initialDelaySeconds }}
  timeoutSeconds: {{ default .default.healths.startup.startupProbe.timeoutSeconds .Values.healths.startup.startupProbe.timeoutSeconds }}
  successThreshold: {{ default .default.healths.startup.startupProbe.successThreshold .Values.healths.startup.startupProbe.successThreshold }}
  failureThreshold: {{ default .default.healths.startup.startupProbe.failureThreshold .Values.healths.startup.startupProbe.failureThreshold }}
  periodSeconds: {{ default .default.healths.startup.startupProbe.periodSeconds .Values.healths.startup.startupProbe.periodSeconds }}
  {{- else }}
  {{- toYaml .default.healths.startup.startupProbe | nindent 2 }}
  {{- end }}
{{- end }}
ports:
  {{- if $livenessEnabled }}
  - name: liveness
    protocol: TCP
    containerPort: {{ default .default.healths.liveness.port .Values.healths.liveness.port }}
  {{- end }}
  {{- if $readinessEnabled }}
  - name: readiness
    protocol: TCP
    containerPort: {{ default .default.healths.readiness.port .Values.healths.readiness.port }}
  {{- end }}
  {{- $restEnabled := .default.servers.rest.enabled }}
  {{- if hasKey .Values.servers.rest "enabled" }}
  {{- $restEnabled = .Values.servers.rest.enabled }}
  {{- end }}
  {{- if $restEnabled }}
  - name: rest
    protocol: TCP
    containerPort: {{ default .default.servers.rest.port .Values.servers.rest.port }}
  {{- end }}
  {{- $grpcEnabled := .default.servers.grpc.enabled }}
  {{- if hasKey .Values.servers.grpc "enabled" }}
  {{- $grpcEnabled = .Values.servers.grpc.enabled }}
  {{- end }}
  {{- if $grpcEnabled }}
  - name: grpc
    protocol: TCP
    containerPort: {{ default .default.servers.grpc.port .Values.servers.grpc.port }}
  {{- end }}
  {{- $pprofEnabled := .default.metrics.pprof.enabled }}
  {{- if hasKey .Values.metrics.pprof "enabled" }}
  {{- $pprofEnabled = .Values.metrics.pprof.enabled }}
  {{- end }}
  {{- if $pprofEnabled }}
  - name: pprof
    protocol: TCP
    containerPort: {{ default .default.metrics.pprof.port .Values.metrics.pprof.port }}
  {{- end }}
{{- end -}}

{/*
Ingress port
*/}
{{- define "vald.ingressPort" -}}
port:
  {{- if regexMatch "^()([1-9]|[1-5]?[0-9]{2,4}|6[1-4][0-9]{3}|65[1-4][0-9]{2}|655[1-2][0-9]|6553[1-5])$" .Values.servicePort -}}
  number: {{ .Values.servicePort }}
  {{- else }}
  name: {{ .Values.servicePort }}
  {{- end -}}
{{- end -}}


{/*
Service ports
*/}
{{- define "vald.servicePorts" -}}
ports:
  {{- $restEnabled := .default.servers.rest.enabled }}
  {{- if hasKey .Values.servers.rest "enabled" }}
  {{- $restEnabled = .Values.servers.rest.enabled }}
  {{- end }}
  {{- if $restEnabled }}
  - name: rest
    port: {{ default .default.servers.rest.servicePort .Values.servers.rest.servicePort }}
    targetPort: {{ default .default.servers.rest.port .Values.servers.rest.port }}
    protocol: TCP
  {{- end }}
  {{- $grpcEnabled := .default.servers.grpc.enabled }}
  {{- if hasKey .Values.servers.grpc "enabled" }}
  {{- $grpcEnabled = .Values.servers.grpc.enabled }}
  {{- end }}
  {{- if $grpcEnabled }}
  - name: grpc
    port: {{ default .default.servers.grpc.servicePort .Values.servers.grpc.servicePort }}
    targetPort: {{ default .default.servers.grpc.port .Values.servers.grpc.port }}
    protocol: TCP
  {{- end }}
  {{- $readinessEnabled := .default.healths.readiness.enabled }}
  {{- if hasKey .Values.healths.readiness "enabled" }}
  {{- $readinessEnabled = .Values.healths.readiness.enabled }}
  {{- end }}
  {{- if $readinessEnabled }}
  - name: readiness
    port: {{ default .default.healths.readiness.servicePort .Values.healths.readiness.servicePort }}
    targetPort: {{ default .default.healths.readiness.port .Values.healths.readiness.port }}
    protocol: TCP
  {{- end }}
  {{- $pprofEnabled := .default.metrics.pprof.enabled }}
  {{- if hasKey .Values.metrics.pprof "enabled" }}
  {{- $pprofEnabled = .Values.metrics.pprof.enabled }}
  {{- end }}
  {{- if $pprofEnabled }}
  - name: pprof
    port: {{ default .default.metrics.pprof.servicePort .Values.metrics.pprof.servicePort }}
    targetPort: {{ default .default.metrics.pprof.port .Values.metrics.pprof.port }}
    protocol: TCP
  {{- end }}
{{- end -}}

{{/*
Server configures that inserted into server_config
*/}}
{{- define "vald.servers" -}}
servers:
  {{- $restEnabled := .default.servers.rest.enabled }}
  {{- if hasKey .Values.servers.rest "enabled" }}
  {{- $restEnabled = .Values.servers.rest.enabled }}
  {{- end }}
  {{- if $restEnabled }}
  - name: rest
    host: {{ default .default.servers.rest.host .Values.servers.rest.host }}
    port: {{ default .default.servers.rest.port .Values.servers.rest.port }}
    {{- if .Values.servers.rest.server }}
    mode: {{ default .default.servers.rest.server.mode .Values.servers.rest.server.mode }}
    probe_wait_time: {{ default .default.servers.rest.server.probe_wait_time .Values.servers.rest.server.probe_wait_time }}
    network: {{ default .default.servers.rest.server.network .Values.servers.rest.server.network | quote }}
    socket_path: {{ default .default.servers.rest.server.socket_path .Values.servers.rest.server.socket_path | quote }}
    http:
      {{- if .Values.servers.rest.server.http }}
      shutdown_duration: {{ default .default.servers.rest.server.http.shutdown_duration .Values.servers.rest.server.http.shutdown_duration }}
      handler_timeout: {{ default .default.servers.rest.server.http.handler_timeout .Values.servers.rest.server.http.handler_timeout }}
      idle_timeout: {{ default .default.servers.rest.server.http.idle_timeout .Values.servers.rest.server.http.idle_timeout }}
      read_header_timeout: {{ default .default.servers.rest.server.http.read_header_timeout .Values.servers.rest.server.http.read_header_timeout }}
      read_timeout: {{ default .default.servers.rest.server.http.read_timeout .Values.servers.rest.server.http.read_timeout }}
      write_timeout: {{ default .default.servers.rest.server.http.write_timeout .Values.servers.rest.server.http.write_timeout }}
      {{- else }}
      {{- toYaml .default.servers.rest.server.http | nindent 6}}
      {{- end }}
    {{- else }}
    {{- toYaml .default.servers.rest.server | nindent 4 }}
    {{- end }}
  {{- end }}
  {{- $grpcEnabled := .default.servers.grpc.enabled }}
  {{- if hasKey .Values.servers.grpc "enabled" }}
  {{- $grpcEnabled = .Values.servers.grpc.enabled }}
  {{- end }}
  {{- if $grpcEnabled }}
  - name: grpc
    host: {{ default .default.servers.grpc.host .Values.servers.grpc.host }}
    port: {{ default .default.servers.grpc.port .Values.servers.grpc.port }}
    {{- if .Values.servers.grpc.server }}
    mode: {{ default .default.servers.grpc.server.mode .Values.servers.grpc.server.mode }}
    probe_wait_time: {{ default .default.servers.grpc.server.probe_wait_time .Values.servers.grpc.server.probe_wait_time | quote }}
    network: {{ default .default.servers.grpc.server.network .Values.servers.grpc.server.network | quote }}
    socket_path: {{ default .default.servers.grpc.server.socket_path .Values.servers.grpc.server.socket_path | quote }}
    grpc:
      {{- if .Values.servers.grpc.server.grpc }}
      {{- $vgrpc := .Values.servers.grpc.server.grpc }}
      {{- $dgrpc := .default.servers.grpc.server.grpc }}
      bidirectional_stream_concurrency: {{ if hasKey $vgrpc "bidirectional_stream_concurrency" }}{{ $vgrpc.bidirectional_stream_concurrency }}{{ else }}{{ $dgrpc.bidirectional_stream_concurrency }}{{ end }}
      max_receive_message_size: {{ if hasKey $vgrpc "max_receive_message_size" }}{{ $vgrpc.max_receive_message_size }}{{ else }}{{ $dgrpc.max_receive_message_size }}{{ end }}
      max_send_message_size: {{ if hasKey $vgrpc "max_send_message_size" }}{{ $vgrpc.max_send_message_size }}{{ else }}{{ $dgrpc.max_send_message_size }}{{ end }}
      initial_window_size: {{ if hasKey $vgrpc "initial_window_size" }}{{ $vgrpc.initial_window_size }}{{ else }}{{ $dgrpc.initial_window_size }}{{ end }}
      initial_conn_window_size: {{ if hasKey $vgrpc "initial_conn_window_size" }}{{ $vgrpc.initial_conn_window_size }}{{ else }}{{ $dgrpc.initial_conn_window_size }}{{ end }}
      keepalive:
        {{- if $vgrpc.keepalive }}
        {{- $vka := $vgrpc.keepalive }}
        {{- $dka := $dgrpc.keepalive }}
        max_conn_idle: {{ if hasKey $vka "max_conn_idle" }}{{ $vka.max_conn_idle | quote }}{{ else }}{{ $dka.max_conn_idle | quote }}{{ end }}
        max_conn_age: {{ if hasKey $vka "max_conn_age" }}{{ $vka.max_conn_age | quote }}{{ else }}{{ $dka.max_conn_age | quote }}{{ end }}
        max_conn_age_grace: {{ if hasKey $vka "max_conn_age_grace" }}{{ $vka.max_conn_age_grace | quote }}{{ else }}{{ $dka.max_conn_age_grace | quote }}{{ end }}
        time: {{ if hasKey $vka "time" }}{{ $vka.time | quote }}{{ else }}{{ $dka.time | quote }}{{ end }}
        timeout: {{ if hasKey $vka "timeout" }}{{ $vka.timeout | quote }}{{ else }}{{ $dka.timeout | quote }}{{ end }}
        min_time: {{ if hasKey $vka "min_time" }}{{ $vka.min_time | quote }}{{ else }}{{ $dka.min_time | quote }}{{ end }}
        permit_without_stream: {{ if hasKey $vka "permit_without_stream" }}{{ $vka.permit_without_stream }}{{ else }}{{ $dka.permit_without_stream }}{{ end }}
        {{- else }}
        {{- toYaml $dgrpc.keepalive | nindent 8 }}
        {{- end }}
      write_buffer_size: {{ if hasKey $vgrpc "write_buffer_size" }}{{ $vgrpc.write_buffer_size }}{{ else }}{{ $dgrpc.write_buffer_size }}{{ end }}
      read_buffer_size: {{ if hasKey $vgrpc "read_buffer_size" }}{{ $vgrpc.read_buffer_size }}{{ else }}{{ $dgrpc.read_buffer_size }}{{ end }}
      connection_timeout: {{ if hasKey $vgrpc "connection_timeout" }}{{ $vgrpc.connection_timeout | quote }}{{ else }}{{ $dgrpc.connection_timeout | quote }}{{ end }}
      max_header_list_size: {{ if hasKey $vgrpc "max_header_list_size" }}{{ $vgrpc.max_header_list_size }}{{ else }}{{ $dgrpc.max_header_list_size }}{{ end }}
      header_table_size: {{ if hasKey $vgrpc "header_table_size" }}{{ $vgrpc.header_table_size }}{{ else }}{{ $dgrpc.header_table_size }}{{ end }}
      max_concurrent_streams: {{ if hasKey $vgrpc "max_concurrent_streams" }}{{ $vgrpc.max_concurrent_streams }}{{ else }}{{ $dgrpc.max_concurrent_streams }}{{ end }}
      num_stream_workers: {{ if hasKey $vgrpc "num_stream_workers" }}{{ $vgrpc.num_stream_workers }}{{ else }}{{ $dgrpc.num_stream_workers }}{{ end }}
      {{- if hasKey $vgrpc "interceptors" }}
      {{- if $vgrpc.interceptors }}
      interceptors:
        {{- toYaml $vgrpc.interceptors | nindent 8 }}
      {{- else }}
      interceptors: []
      {{- end }}
      {{- else if $dgrpc.interceptors }}
      interceptors:
        {{- toYaml $dgrpc.interceptors | nindent 8 }}
      {{- else }}
      interceptors: []
      {{- end }}
      shared_write_buffer: {{ if hasKey $vgrpc "shared_write_buffer" }}{{ $vgrpc.shared_write_buffer }}{{ else }}{{ $dgrpc.shared_write_buffer }}{{ end }}
      wait_for_handlers: {{ if hasKey $vgrpc "wait_for_handlers" }}{{ $vgrpc.wait_for_handlers }}{{ else }}{{ $dgrpc.wait_for_handlers }}{{ end }}
      enable_reflection: {{ if hasKey $vgrpc "enable_reflection" }}{{ $vgrpc.enable_reflection }}{{ else }}{{ $dgrpc.enable_reflection }}{{ end }}
      enable_admin: {{ if hasKey $vgrpc "enable_admin" }}{{ $vgrpc.enable_admin }}{{ else }}{{ $dgrpc.enable_admin }}{{ end }}
      enable_channelz: {{ if hasKey $vgrpc "enable_channelz" }}{{ $vgrpc.enable_channelz }}{{ else }}{{ $dgrpc.enable_channelz }}{{ end }}
      {{- else }}
      {{- toYaml .default.servers.grpc.server.grpc | nindent 6 }}
      {{- end }}
    restart: true
    {{- else }}
    {{- toYaml .default.servers.grpc.server | nindent 4 }}
    {{- end }}
  {{- end }}
health_check_servers:
  {{- $livenessEnabled := .default.healths.liveness.enabled }}
  {{- if hasKey .Values.healths.liveness "enabled" }}
  {{- $livenessEnabled = .Values.healths.liveness.enabled }}
  {{- end }}
  {{- if $livenessEnabled }}
  - name: liveness
    host: {{ default .default.healths.liveness.host .Values.healths.liveness.host }}
    port: {{ default .default.healths.liveness.port .Values.healths.liveness.port }}
    {{- if .Values.healths.liveness.server }}
    mode: {{ default .default.healths.liveness.server.mode .Values.healths.liveness.server.mode | quote }}
    probe_wait_time: {{ default .default.healths.liveness.server.probe_wait_time .Values.healths.liveness.server.probe_wait_time | quote }}
    network: {{ default .default.healths.liveness.server.network .Values.healths.liveness.server.network | quote }}
    socket_path: {{ default .default.healths.liveness.server.socket_path .Values.healths.liveness.server.socket_path | quote }}
    http:
      {{- if .Values.healths.liveness.server.http }}
      shutdown_duration: {{ default .default.healths.liveness.server.http.shutdown_duration .Values.healths.liveness.server.http.shutdown_duration | quote }}
      handler_timeout: {{ default .default.healths.liveness.server.http.handler_timeout .Values.healths.liveness.server.http.handler_timeout | quote }}
      idle_timeout: {{ default .default.healths.liveness.server.http.idle_timeout .Values.healths.liveness.server.http.idle_timeout | quote }}
      read_header_timeout: {{ default .default.healths.liveness.server.http.read_header_timeout .Values.healths.liveness.server.http.read_header_timeout | quote }}
      read_timeout: {{ default .default.healths.liveness.server.http.read_timeout .Values.healths.liveness.server.http.read_timeout | quote }}
      write_timeout: {{ default .default.healths.liveness.server.http.write_timeout .Values.healths.liveness.server.http.write_timeout | quote }}
      {{- else }}
      {{- toYaml .default.healths.liveness.server.http | nindent 6 }}
      {{- end }}
    {{- else }}
    {{- toYaml .default.healths.liveness.server | nindent 4 }}
    {{- end }}
  {{- end }}
  {{- $readinessEnabled := .default.healths.readiness.enabled }}
  {{- if hasKey .Values.healths.readiness "enabled" }}
  {{- $readinessEnabled = .Values.healths.readiness.enabled }}
  {{- end }}
  {{- if $readinessEnabled }}
  - name: readiness
    host: {{ default .default.healths.readiness.host .Values.healths.readiness.host }}
    port: {{ default .default.healths.readiness.port .Values.healths.readiness.port }}
    {{- if .Values.healths.readiness.server }}
    mode: {{ default .default.healths.readiness.server.mode .Values.healths.readiness.server.mode | quote }}
    probe_wait_time: {{ default .default.healths.readiness.server.probe_wait_time .Values.healths.readiness.server.probe_wait_time | quote }}
    network: {{ default .default.healths.readiness.server.network .Values.healths.readiness.server.network | quote }}
    socket_path: {{ default .default.healths.readiness.server.socket_path .Values.healths.readiness.server.socket_path | quote }}
    http:
      {{- if .Values.healths.readiness.server.http }}
      shutdown_duration: {{ default .default.healths.readiness.server.http.shutdown_duration .Values.healths.readiness.server.http.shutdown_duration | quote }}
      handler_timeout: {{ default .default.healths.readiness.server.http.handler_timeout .Values.healths.readiness.server.http.handler_timeout | quote }}
      idle_timeout: {{ default .default.healths.readiness.server.http.idle_timeout .Values.healths.readiness.server.http.idle_timeout | quote }}
      read_header_timeout: {{ default .default.healths.readiness.server.http.read_header_timeout .Values.healths.readiness.server.http.read_header_timeout | quote }}
      read_timeout: {{ default .default.healths.readiness.server.http.read_timeout .Values.healths.readiness.server.http.read_timeout | quote }}
      write_timeout: {{ default .default.healths.readiness.server.http.write_timeout .Values.healths.readiness.server.http.write_timeout | quote }}
      {{- else }}
      {{- toYaml .default.healths.readiness.server.http | nindent 6 }}
      {{- end }}
    {{- else }}
    {{- toYaml .default.healths.readiness.server | nindent 4 }}
    {{- end }}
  {{- end }}
metrics_servers:
  {{- $pprofEnabled := .default.metrics.pprof.enabled }}
  {{- if hasKey .Values.metrics.pprof "enabled" }}
  {{- $pprofEnabled = .Values.metrics.pprof.enabled }}
  {{- end }}
  {{- if $pprofEnabled }}
  - name: pprof
    host: {{ default .default.metrics.pprof.host .Values.metrics.pprof.host }}
    port: {{ default .default.metrics.pprof.port .Values.metrics.pprof.port }}
    {{- if .Values.metrics.pprof.server }}
    mode: {{ default .default.metrics.pprof.server.mode .Values.metrics.pprof.server.mode }}
    probe_wait_time: {{ default .default.metrics.pprof.server.probe_wait_time .Values.metrics.pprof.server.probe_wait_time }}
    network: {{ default .default.metrics.pprof.server.network .Values.metrics.pprof.server.network | quote }}
    socket_path: {{ default .default.metrics.pprof.server.socket_path .Values.metrics.pprof.server.socket_path | quote }}
    http:
      {{- if .Values.metrics.pprof.server.http }}
      shutdown_duration: {{ default .default.metrics.pprof.server.http.shutdown_duration .Values.metrics.pprof.server.http.shutdown_duration }}
      handler_timeout: {{ default .default.metrics.pprof.server.http.handler_timeout .Values.metrics.pprof.server.http.handler_timeout }}
      idle_timeout: {{ default .default.metrics.pprof.server.http.idle_timeout .Values.metrics.pprof.server.http.idle_timeout }}
      read_header_timeout: {{ default .default.metrics.pprof.server.http.read_header_timeout .Values.metrics.pprof.server.http.read_header_timeout }}
      read_timeout: {{ default .default.metrics.pprof.server.http.read_timeout .Values.metrics.pprof.server.http.read_timeout }}
      write_timeout: {{ default .default.metrics.pprof.server.http.write_timeout .Values.metrics.pprof.server.http.write_timeout }}
      {{- else }}
      {{- toYaml .default.metrics.pprof.server.http | nindent 6 }}
      {{- end }}
    {{- else }}
    {{- toYaml .default.metrics.pprof.server | nindent 4 }}
    {{- end }}
  {{- end }}
startup_strategy:
  {{- if $livenessEnabled }}
  - liveness
  {{- end }}
  {{- if $pprofEnabled }}
  - pprof
  {{- end }}
  {{- if $grpcEnabled }}
  - grpc
  {{- end }}
  {{- if $restEnabled }}
  - rest
  {{- end }}
  {{- if $readinessEnabled }}
  - readiness
  {{- end }}
shutdown_strategy:
  {{- if $readinessEnabled }}
  - readiness
  {{- end }}
  {{- if $restEnabled }}
  - rest
  {{- end }}
  {{- if $grpcEnabled }}
  - grpc
  {{- end }}
  {{- if $pprofEnabled }}
  - pprof
  {{- end }}
  {{- if $livenessEnabled }}
  - liveness
  {{- end }}
full_shutdown_duration: {{ default .default.full_shutdown_duration .Values.full_shutdown_duration }}
tls:
  {{- if .Values.tls }}
  enabled: {{ default .default.tls.enabled .Values.tls.enabled }}
  cert: {{ default .default.tls.cert .Values.tls.cert | quote }}
  key: {{ default .default.tls.key .Values.tls.key | quote }}
  ca: {{ default .default.tls.ca .Values.tls.ca | quote }}
  crl: {{ default .default.tls.crl .Values.tls.crl | quote }}
  insecure_skip_verify: {{ default .default.tls.insecure_skip_verify .Values.tls.insecure_skip_verify }}
  hot_reload: {{ default .default.tls.hot_reload .Values.tls.hot_reload }}
  {{- else }}
  {{- toYaml .default.tls | nindent 2 }}
  {{- end }}
{{- end -}}

{{/*
gRPC client addr configuration
*/}}
{{- define "vald.grpc.client.addrs" -}}
{{- if .Values -}}
addrs:
  {{- toYaml .Values | nindent 2 }}
{{- else if .default -}}
addrs:
  {{- toYaml .default | nindent 2 }}
{{- else -}}
addrs: []
{{- end -}}
{{- end -}}

{{/*
gRPC client configuration
*/}}
{{- define "vald.grpc.client" -}}
health_check_duration: {{ if hasKey .Values "health_check_duration" }}{{ .Values.health_check_duration | quote }}{{ else }}{{ .default.health_check_duration | quote }}{{ end }}
connection_pool:
  {{- if .Values.connection_pool }}
  {{- $vcp := .Values.connection_pool }}
  {{- $dcp := .default.connection_pool }}
  enable_dns_resolver: {{ if hasKey $vcp "enable_dns_resolver" }}{{ $vcp.enable_dns_resolver }}{{ else }}{{ $dcp.enable_dns_resolver }}{{ end }}
  enable_rebalance: {{ if hasKey $vcp "enable_rebalance" }}{{ $vcp.enable_rebalance }}{{ else }}{{ $dcp.enable_rebalance }}{{ end }}
  rebalance_duration: {{ if hasKey $vcp "rebalance_duration" }}{{ $vcp.rebalance_duration | quote }}{{ else }}{{ $dcp.rebalance_duration | quote }}{{ end }}
  size: {{ if hasKey $vcp "size" }}{{ $vcp.size }}{{ else }}{{ $dcp.size }}{{ end }}
  old_conn_close_duration: {{ if hasKey $vcp "old_conn_close_duration" }}{{ $vcp.old_conn_close_duration | quote }}{{ else }}{{ $dcp.old_conn_close_duration | quote }}{{ end }}
  enable_metrics: {{ if hasKey $vcp "enable_metrics" }}{{ $vcp.enable_metrics }}{{ else }}{{ $dcp.enable_metrics }}{{ end }}
  {{- else }}
  {{- toYaml .default.connection_pool | nindent 2 }}
  {{- end }}
backoff:
  {{- if .Values.backoff }}
  {{- $vbo := .Values.backoff }}
  {{- $dbo := .default.backoff }}
  initial_duration: {{ if hasKey $vbo "initial_duration" }}{{ $vbo.initial_duration | quote }}{{ else }}{{ $dbo.initial_duration | quote }}{{ end }}
  backoff_time_limit: {{ if hasKey $vbo "backoff_time_limit" }}{{ $vbo.backoff_time_limit | quote }}{{ else }}{{ $dbo.backoff_time_limit | quote }}{{ end }}
  maximum_duration: {{ if hasKey $vbo "maximum_duration" }}{{ $vbo.maximum_duration | quote }}{{ else }}{{ $dbo.maximum_duration | quote }}{{ end }}
  jitter_limit: {{ if hasKey $vbo "jitter_limit" }}{{ $vbo.jitter_limit | quote }}{{ else }}{{ $dbo.jitter_limit | quote }}{{ end }}
  backoff_factor: {{ if hasKey $vbo "backoff_factor" }}{{ $vbo.backoff_factor }}{{ else }}{{ $dbo.backoff_factor }}{{ end }}
  retry_count: {{ if hasKey $vbo "retry_count" }}{{ $vbo.retry_count }}{{ else }}{{ $dbo.retry_count }}{{ end }}
  enable_error_log: {{ if hasKey $vbo "enable_error_log" }}{{ $vbo.enable_error_log }}{{ else }}{{ $dbo.enable_error_log }}{{ end }}
  {{- else }}
  {{- toYaml .default.backoff | nindent 2 }}
  {{- end }}
circuit_breaker:
  {{- if .Values.circuit_breaker }}
  {{- $vcb := .Values.circuit_breaker }}
  {{- $dcb := .default.circuit_breaker }}
  closed_error_rate: {{ if hasKey $vcb "closed_error_rate" }}{{ $vcb.closed_error_rate }}{{ else }}{{ $dcb.closed_error_rate }}{{ end }}
  half_open_error_rate: {{ if hasKey $vcb "half_open_error_rate" }}{{ $vcb.half_open_error_rate }}{{ else }}{{ $dcb.half_open_error_rate }}{{ end }}
  min_samples: {{ if hasKey $vcb "min_samples" }}{{ $vcb.min_samples }}{{ else }}{{ $dcb.min_samples }}{{ end }}
  open_timeout: {{ if hasKey $vcb "open_timeout" }}{{ $vcb.open_timeout | quote }}{{ else }}{{ $dcb.open_timeout | quote }}{{ end }}
  closed_refresh_timeout: {{ if hasKey $vcb "closed_refresh_timeout" }}{{ $vcb.closed_refresh_timeout | quote }}{{ else }}{{ $dcb.closed_refresh_timeout | quote }}{{ end }}
  {{- else }}
  {{- toYaml .default.circuit_breaker | nindent 2 }}
  {{- end }}
call_option:
  {{- if .Values.call_option }}
  {{- $vco := .Values.call_option }}
  {{- $dco := .default.call_option }}
  wait_for_ready: {{ if hasKey $vco "wait_for_ready" }}{{ $vco.wait_for_ready }}{{ else }}{{ $dco.wait_for_ready }}{{ end }}
  max_retry_rpc_buffer_size: {{ if hasKey $vco "max_retry_rpc_buffer_size" }}{{ $vco.max_retry_rpc_buffer_size }}{{ else }}{{ $dco.max_retry_rpc_buffer_size }}{{ end }}
  max_recv_msg_size: {{ if hasKey $vco "max_recv_msg_size" }}{{ $vco.max_recv_msg_size }}{{ else }}{{ $dco.max_recv_msg_size }}{{ end }}
  max_send_msg_size: {{ if hasKey $vco "max_send_msg_size" }}{{ $vco.max_send_msg_size }}{{ else }}{{ $dco.max_send_msg_size }}{{ end }}
  content_subtype: {{ if hasKey $vco "content_subtype" }}{{ $vco.content_subtype | quote }}{{ else }}{{ $dco.content_subtype | quote }}{{ end }}
  {{- else }}
  {{- toYaml .default.call_option | nindent 2 }}
  {{- end }}
dial_option:
  {{- if .Values.dial_option }}
  {{- $vdo := .Values.dial_option }}
  {{- $ddo := .default.dial_option }}
  write_buffer_size: {{ if hasKey $vdo "write_buffer_size" }}{{ $vdo.write_buffer_size }}{{ else }}{{ $ddo.write_buffer_size }}{{ end }}
  read_buffer_size: {{ if hasKey $vdo "read_buffer_size" }}{{ $vdo.read_buffer_size }}{{ else }}{{ $ddo.read_buffer_size }}{{ end }}
  initial_window_size: {{ if hasKey $vdo "initial_window_size" }}{{ $vdo.initial_window_size }}{{ else }}{{ $ddo.initial_window_size }}{{ end }}
  initial_connection_window_size: {{ if hasKey $vdo "initial_connection_window_size" }}{{ $vdo.initial_connection_window_size }}{{ else }}{{ $ddo.initial_connection_window_size }}{{ end }}
  max_msg_size: {{ if hasKey $vdo "max_msg_size" }}{{ $vdo.max_msg_size }}{{ else }}{{ $ddo.max_msg_size }}{{ end }}
  max_header_list_size: {{ if hasKey $vdo "max_header_list_size" }}{{ $vdo.max_header_list_size }}{{ else }}{{ $ddo.max_header_list_size }}{{ end }}
  max_call_attempts: {{ if hasKey $vdo "max_call_attempts" }}{{ $vdo.max_call_attempts }}{{ else }}{{ $ddo.max_call_attempts }}{{ end }}
  backoff_max_delay: {{ if hasKey $vdo "backoff_max_delay" }}{{ $vdo.backoff_max_delay | quote }}{{ else }}{{ $ddo.backoff_max_delay | quote }}{{ end }}
  backoff_base_delay: {{ if hasKey $vdo "backoff_base_delay" }}{{ $vdo.backoff_base_delay | quote }}{{ else }}{{ $ddo.backoff_base_delay | quote }}{{ end }}
  backoff_multiplier: {{ if hasKey $vdo "backoff_multiplier" }}{{ $vdo.backoff_multiplier }}{{ else }}{{ $ddo.backoff_multiplier }}{{ end }}
  backoff_jitter: {{ if hasKey $vdo "backoff_jitter" }}{{ $vdo.backoff_jitter }}{{ else }}{{ $ddo.backoff_jitter }}{{ end }}
  min_connection_timeout: {{ if hasKey $vdo "min_connection_timeout" }}{{ $vdo.min_connection_timeout | quote }}{{ else }}{{ $ddo.min_connection_timeout | quote }}{{ end }}
  enable_backoff: {{ if hasKey $vdo "enable_backoff" }}{{ $vdo.enable_backoff }}{{ else }}{{ $ddo.enable_backoff }}{{ end }}
  disable_retry: {{ if hasKey $vdo "disable_retry" }}{{ $vdo.disable_retry }}{{ else }}{{ $ddo.disable_retry }}{{ end }}
  insecure: {{ if hasKey $vdo "insecure" }}{{ $vdo.insecure }}{{ else }}{{ $ddo.insecure }}{{ end }}
  shared_write_buffer: {{ if hasKey $vdo "shared_write_buffer" }}{{ $vdo.shared_write_buffer }}{{ else }}{{ $ddo.shared_write_buffer }}{{ end }}
  authority: {{ if hasKey $vdo "authority" }}{{ $vdo.authority | quote }}{{ else }}{{ $ddo.authority | quote }}{{ end }}
  idle_timeout: {{ if hasKey $vdo "idle_timeout" }}{{ $vdo.idle_timeout | quote }}{{ else }}{{ $ddo.idle_timeout | quote }}{{ end }}
  user_agent: {{ if hasKey $vdo "user_agent" }}{{ $vdo.user_agent | quote }}{{ else }}{{ $ddo.user_agent | quote }}{{ end }}
  timeout: {{ if hasKey $vdo "timeout" }}{{ $vdo.timeout | quote }}{{ else }}{{ $ddo.timeout | quote }}{{ end }}
  {{- if hasKey $vdo "interceptors" }}
  {{- if $vdo.interceptors }}
  interceptors:
    {{- toYaml $vdo.interceptors | nindent 4 }}
  {{- else }}
  interceptors: []
  {{- end }}
  {{- else if $ddo.interceptors }}
  interceptors:
    {{- toYaml $ddo.interceptors | nindent 4 }}
  {{- else }}
  interceptors: []
  {{- end }}
  net:
    {{- if $vdo.net }}
    {{- $vnet := $vdo.net }}
    {{- $dnet := $ddo.net }}
    network: {{ if hasKey $vnet "network" }}{{ $vnet.network | quote }}{{ else }}{{ $dnet.network | quote }}{{ end }}
    dns:
      {{- if $vnet.dns }}
      {{- $vdns := $vnet.dns }}
      {{- $ddns := $dnet.dns }}
      cache_enabled: {{ if hasKey $vdns "cache_enabled" }}{{ $vdns.cache_enabled }}{{ else }}{{ $ddns.cache_enabled }}{{ end }}
      refresh_duration: {{ if hasKey $vdns "refresh_duration" }}{{ $vdns.refresh_duration | quote }}{{ else }}{{ $ddns.refresh_duration | quote }}{{ end }}
      cache_expiration: {{ if hasKey $vdns "cache_expiration" }}{{ $vdns.cache_expiration | quote }}{{ else }}{{ $ddns.cache_expiration | quote }}{{ end }}
      {{- else }}
      {{- toYaml $dnet.dns | nindent 6 }}
      {{- end }}
    dialer:
      {{- if $vnet.dialer }}
      {{- $vdialer := $vnet.dialer }}
      {{- $ddialer := $dnet.dialer }}
      timeout: {{ if hasKey $vdialer "timeout" }}{{ $vdialer.timeout | quote }}{{ else }}{{ $ddialer.timeout | quote }}{{ end }}
      keepalive: {{ if hasKey $vdialer "keepalive" }}{{ $vdialer.keepalive | quote }}{{ else }}{{ $ddialer.keepalive | quote }}{{ end }}
      dual_stack_enabled: {{ if hasKey $vdialer "dual_stack_enabled" }}{{ $vdialer.dual_stack_enabled }}{{ else }}{{ $ddialer.dual_stack_enabled }}{{ end }}
      {{- else }}
      {{- toYaml $dnet.dialer | nindent 6 }}
      {{- end }}
    tls:
      {{- if $vnet.tls }}
      {{- $vtls := $vnet.tls }}
      {{- $dtls := $dnet.tls }}
      enabled: {{ if hasKey $vtls "enabled" }}{{ $vtls.enabled }}{{ else }}{{ $dtls.enabled }}{{ end }}
      cert: {{ if hasKey $vtls "cert" }}{{ $vtls.cert | quote }}{{ else }}{{ $dtls.cert | quote }}{{ end }}
      key: {{ if hasKey $vtls "key" }}{{ $vtls.key | quote }}{{ else }}{{ $dtls.key | quote }}{{ end }}
      ca: {{ if hasKey $vtls "ca" }}{{ $vtls.ca | quote }}{{ else }}{{ $dtls.ca | quote }}{{ end }}
      crl: {{ if hasKey $vtls "crl" }}{{ $vtls.crl | quote }}{{ else }}{{ $dtls.crl | quote }}{{ end }}
      insecure_skip_verify: {{ if hasKey $vtls "insecure_skip_verify" }}{{ $vtls.insecure_skip_verify }}{{ else }}{{ $dtls.insecure_skip_verify }}{{ end }}
      hot_reload: {{ if hasKey $vtls "hot_reload" }}{{ $vtls.hot_reload }}{{ else }}{{ $dtls.hot_reload }}{{ end }}
      server_name: {{ if hasKey $vtls "server_name" }}{{ $vtls.server_name | quote }}{{ else }}{{ $dtls.server_name | quote }}{{ end }}
      client_auth: {{ if hasKey $vtls "client_auth" }}{{ $vtls.client_auth | quote }}{{ else }}{{ $dtls.client_auth | quote }}{{ end }}
      {{- else }}
      {{- toYaml $dnet.tls | nindent 6 }}
      {{- end }}
    socket_option:
      {{- if $vnet.socket_option }}
      {{- $vso := $vnet.socket_option }}
      {{- $dso := $dnet.socket_option }}
      reuse_port: {{ if hasKey $vso "reuse_port" }}{{ $vso.reuse_port }}{{ else }}{{ $dso.reuse_port }}{{ end }}
      reuse_addr: {{ if hasKey $vso "reuse_addr" }}{{ $vso.reuse_addr }}{{ else }}{{ $dso.reuse_addr }}{{ end }}
      tcp_fast_open: {{ if hasKey $vso "tcp_fast_open" }}{{ $vso.tcp_fast_open }}{{ else }}{{ $dso.tcp_fast_open }}{{ end }}
      tcp_no_delay: {{ if hasKey $vso "tcp_no_delay" }}{{ $vso.tcp_no_delay }}{{ else }}{{ $dso.tcp_no_delay }}{{ end }}
      tcp_cork: {{ if hasKey $vso "tcp_cork" }}{{ $vso.tcp_cork }}{{ else }}{{ $dso.tcp_cork }}{{ end }}
      tcp_quick_ack: {{ if hasKey $vso "tcp_quick_ack" }}{{ $vso.tcp_quick_ack }}{{ else }}{{ $dso.tcp_quick_ack }}{{ end }}
      tcp_defer_accept: {{ if hasKey $vso "tcp_defer_accept" }}{{ $vso.tcp_defer_accept }}{{ else }}{{ $dso.tcp_defer_accept }}{{ end }}
      ip_transparent: {{ if hasKey $vso "ip_transparent" }}{{ $vso.ip_transparent }}{{ else }}{{ $dso.ip_transparent }}{{ end }}
      ip_recover_destination_addr: {{ if hasKey $vso "ip_recover_destination_addr" }}{{ $vso.ip_recover_destination_addr }}{{ else }}{{ $dso.ip_recover_destination_addr }}{{ end }}
      {{- else }}
      {{- toYaml $dnet.socket_option | nindent 6 }}
      {{- end }}
    {{- else }}
    {{- toYaml $ddo.net | nindent 4 }}
    {{- end }}
  keepalive:
    {{- if $vdo.keepalive }}
    {{- $vka := $vdo.keepalive }}
    {{- $dka := $ddo.keepalive }}
    time: {{ if hasKey $vka "time" }}{{ $vka.time | quote }}{{ else }}{{ $dka.time | quote }}{{ end }}
    timeout: {{ if hasKey $vka "timeout" }}{{ $vka.timeout | quote }}{{ else }}{{ $dka.timeout | quote }}{{ end }}
    permit_without_stream: {{ if hasKey $vka "permit_without_stream" }}{{ $vka.permit_without_stream }}{{ else }}{{ $dka.permit_without_stream }}{{ end }}
    {{- else }}
    {{- toYaml $ddo.keepalive | nindent 4 }}
    {{- end }}
  {{- else }}
  {{- toYaml .default.dial_option | nindent 2 }}
  {{- end }}
tls:
  {{- if .Values.tls }}
  {{- $vtls := .Values.tls }}
  {{- $dtls := .default.tls }}
  enabled: {{ if hasKey $vtls "enabled" }}{{ $vtls.enabled }}{{ else }}{{ $dtls.enabled }}{{ end }}
  cert: {{ if hasKey $vtls "cert" }}{{ $vtls.cert | quote }}{{ else }}{{ $dtls.cert | quote }}{{ end }}
  key: {{ if hasKey $vtls "key" }}{{ $vtls.key | quote }}{{ else }}{{ $dtls.key | quote }}{{ end }}
  ca: {{ if hasKey $vtls "ca" }}{{ $vtls.ca | quote }}{{ else }}{{ $dtls.ca | quote }}{{ end }}
  crl: {{ if hasKey $vtls "crl" }}{{ $vtls.crl | quote }}{{ else }}{{ $dtls.crl | quote }}{{ end }}
  insecure_skip_verify: {{ if hasKey $vtls "insecure_skip_verify" }}{{ $vtls.insecure_skip_verify }}{{ else }}{{ $dtls.insecure_skip_verify }}{{ end }}
  hot_reload: {{ if hasKey $vtls "hot_reload" }}{{ $vtls.hot_reload }}{{ else }}{{ $dtls.hot_reload }}{{ end }}
  server_name: {{ if hasKey $vtls "server_name" }}{{ $vtls.server_name | quote }}{{ else }}{{ $dtls.server_name | quote }}{{ end }}
  client_auth: {{ if hasKey $vtls "client_auth" }}{{ $vtls.client_auth | quote }}{{ else }}{{ $dtls.client_auth | quote }}{{ end }}
  {{- else }}
  {{- toYaml .default.tls | nindent 2 }}
  {{- end }}
{{- end -}}

{{/*
observability
*/}}
{{- define "vald.observability" -}}
enabled: {{ default .default.enabled .Values.enabled }}
otlp:
  {{- if .Values.otlp }}
  collector_endpoint: {{ default .default.otlp.collector_endpoint .Values.otlp.collector_endpoint | quote }}
  trace_batch_timeout: {{ default .default.otlp.trace_batch_timeout .Values.otlp.trace_batch_timeout | quote }}
  trace_export_timeout: {{ default .default.otlp.trace_export_timeout .Values.otlp.trace_export_timeout | quote }}
  trace_max_export_batch_size: {{ default .default.otlp.trace_max_export_batch_size .Values.otlp.trace_max_export_batch_size }}
  trace_max_queue_size: {{ default .default.otlp.trace_max_queue_size .Values.otlp.trace_max_queue_size }}
  metrics_export_interval: {{ default .default.otlp.metrics_export_interval .Values.otlp.metrics_export_interval | quote }}
  metrics_export_timeout: {{ default .default.otlp.metrics_export_timeout .Values.otlp.metrics_export_timeout | quote }}
  attribute:
    {{- if .Values.otlp.attribute }}
    namespace: {{ default .default.otlp.attribute.namespace .Values.otlp.attribute.namespace | quote }}
    pod_name: {{ default .default.otlp.attribute.pod_name .Values.otlp.attribute.pod_name | quote }}
    node_name: {{ default .default.otlp.attribute.node_name .Values.otlp.attribute.node_name | quote }}
    service_name: {{ default .default.otlp.attribute.service_name .Values.otlp.attribute.service_name | quote }}
    {{- else }}
    {{- toYaml .default.otlp.attribute | nindent 4 }}
    {{- end }}
  {{- else }}
  {{- toYaml .default.otlp | nindent 2 }}
  {{- end }}
metrics:
  {{- if .Values.metrics }}
  enable_version_info: {{ default .default.metrics.enable_version_info .Values.metrics.enable_version_info }}
  {{- if .Values.metrics.version_info_labels }}
  version_info_labels:
    {{- toYaml .Values.metrics.version_info_labels | nindent 4 }}
  {{- else if .default.metrics.version_info_labels }}
  version_info_labels:
    {{- toYaml .default.metrics.version_info_labels | nindent 4 }}
  {{- else }}
  version_info_labels: []
  {{- end }}
  enable_memory: {{ default .default.metrics.enable_memory .Values.metrics.enable_memory }}
  enable_goroutine: {{ default .default.metrics.enable_goroutine .Values.metrics.enable_goroutine }}
  enable_cgo: {{ default .default.metrics.enable_cgo .Values.metrics.enable_cgo }}
  {{- else }}
  {{- toYaml .default.metrics | nindent 2 }}
  {{- end }}
trace:
  {{- if .Values.trace }}
  enabled: {{ default .default.trace.enabled .Values.trace.enabled }}
  {{- else }}
  {{- toYaml .default.trace | nindent 2 }}
  {{- end }}
{{- end -}}

{{/*
Full image reference with optional registry prefix.
Args: registry, globalRegistry, repository, tag
*/}}
{{- define "vald.image" -}}
{{- $registry := default .globalRegistry .registry | trimSuffix "/" -}}
{{- if $registry -}}
{{- printf "%s/%s:%s" $registry .repository .tag -}}
{{- else -}}
{{- printf "%s:%s" .repository .tag -}}
{{- end -}}
{{- end -}}

{{/*
initContainers
*/}}
{{- define "vald.initContainers" -}}
{{- range .initContainers -}}
{{- if .type }}
- name: {{ .name }}
  image: {{ if $.Values.defaults.image.registry }}{{ $.Values.defaults.image.registry | trimSuffix "/" }}/{{ end }}{{ .image }}
  imagePullPolicy: {{ .imagePullPolicy }}
  {{- if eq .type "wait-for" }}
  command:
    - /bin/sh
    - -e
    - -c
    - |
      {{- if eq .target "discoverer" }}
      {{- $discovererReadinessPort := default $.Values.defaults.server_config.healths.readiness.port $.Values.discoverer.server_config.healths.readiness.port }}
      {{- $discovererReadinessPath := default $.Values.defaults.server_config.healths.readiness.readinessProbe.httpGet.path .readinessPath }}
      until [ "$(wget --server-response --spider --quiet http://{{ $.Values.discoverer.name }}.{{ $.namespace }}.svc.cluster.local:{{ $discovererReadinessPort }}{{ $discovererReadinessPath }} 2>&1 | awk 'NR==1{print $2}')" == "200" ]; do
      {{- else if eq .target "agent" }}
      {{- if eq (lower $.Values.agent.algorithm) "zvec" }}
      {{- $agentGRPCPort := default $.Values.defaults.server_config.servers.grpc.servicePort $.Values.agent.server_config.servers.grpc.servicePort }}
      until nc -z -w 2 {{ $.Values.agent.name }}.{{ $.namespace }}.svc.cluster.local {{ $agentGRPCPort }}; do
      {{- else }}
      {{- $agentReadinessPort := default $.Values.defaults.server_config.healths.readiness.port $.Values.agent.server_config.healths.readiness.port }}
      {{- $agentReadinessPath := default $.Values.defaults.server_config.healths.readiness.readinessProbe.httpGet.path .readinessPath }}
      until [ "$(wget --server-response --spider --quiet http://{{ $.Values.agent.name }}.{{ $.namespace }}.svc.cluster.local:{{ $agentReadinessPort }}{{ $agentReadinessPath }} 2>&1 | awk 'NR==1{print $2}')" == "200" ]; do
      {{- end }}
      {{- else if eq .target "agent-readreplica" }}
      {{- $agentReadReplicaReadinessPort := default $.Values.defaults.server_config.healths.readiness.port $.Values.agent.server_config.healths.readiness.port }}
      {{- $agentReadReplicaReadinessPath := default $.Values.defaults.server_config.healths.readiness.readinessProbe.httpGet.path .readinessPath }}
      until [ "$(wget --server-response --spider --quiet http://{{ $.Values.agent.readreplica.name }}-0.{{ $.namespace }}.svc.cluster.local:{{ $agentReadReplicaReadinessPort }}{{ $agentReadReplicaReadinessPath }} 2>&1 | awk 'NR==1{print $2}')" == "200" ]; do
      {{- else if eq .target "gateway-lb" }}
      {{- $lbGatewayReadinessPort := default $.Values.defaults.server_config.healths.readiness.port $.Values.gateway.lb.server_config.healths.readiness.port }}
      {{- $lbGatewayReadinessPath := default $.Values.defaults.server_config.healths.readiness.readinessProbe.httpGet.path .readinessPath }}
      until [ "$(wget --server-response --spider --quiet http://{{ $.Values.gateway.lb.name }}.{{ $.namespace }}.svc.cluster.local:{{ $lbGatewayReadinessPort }}{{ $lbGatewayReadinessPath }} 2>&1 | awk 'NR==1{print $2}')" == "200" ]; do
      {{- else if .untilCondition }}
      until [ {{ .untilCondition }} ]; do
      {{- else if .whileCondition }}
      while [ {{ .whileCondition }} ]; do
      {{- end }}
        echo "waiting for {{ .target }} to be ready..."
        sleep {{ .sleepDuration }};
      done
  {{- else if eq .type "limit-vsz" }}
  command:
    - /bin/sh
    - -e
    - -c
    - |
      set -eu
      cgroup_rsslimit="/sys/fs/cgroup/memory/memory.limit_in_bytes"
      if [ -r "$cgroup_rsslimit" ] ; then
        rsslimit=`cat "$cgroup_rsslimit"`
        vszlimit=`expr $rsslimit / 1024`
        ulimit -v $vszlimit
      fi
  {{- end }}
  {{- if .env }}
  env:
    {{- toYaml .env | nindent 4 }}
  {{- end }}
  {{- if .volumeMounts }}
  volumeMounts:
    {{- toYaml .volumeMounts | nindent 4 }}
  {{- end }}
{{- else }}
- {{ . | toYaml | nindent 2 | trim }}
{{- end }}
{{- end }}
{{- end -}}

{{/*
Affinity rules
*/}}
{{- define "vald.affinity" -}}
nodeAffinity:
  {{- if .nodeAffinity.preferredDuringSchedulingIgnoredDuringExecution }}
  preferredDuringSchedulingIgnoredDuringExecution:
    {{- toYaml .nodeAffinity.preferredDuringSchedulingIgnoredDuringExecution | nindent 4 }}
  {{- else }}
  preferredDuringSchedulingIgnoredDuringExecution: []
  {{- end }}
  {{- if .nodeAffinity.requiredDuringSchedulingIgnoredDuringExecution.nodeSelectorTerms }}
  requiredDuringSchedulingIgnoredDuringExecution:
    nodeSelectorTerms:
      {{- toYaml .nodeAffinity.requiredDuringSchedulingIgnoredDuringExecution.nodeSelectorTerms | nindent 6 }}
  {{- end }}
podAffinity:
  {{- if .podAffinity.preferredDuringSchedulingIgnoredDuringExecution }}
  preferredDuringSchedulingIgnoredDuringExecution:
    {{- toYaml .podAffinity.preferredDuringSchedulingIgnoredDuringExecution | nindent 4 }}
  {{- else }}
  preferredDuringSchedulingIgnoredDuringExecution: []
  {{- end }}
  {{- if .podAffinity.requiredDuringSchedulingIgnoredDuringExecution }}
  requiredDuringSchedulingIgnoredDuringExecution:
    {{- toYaml .podAffinity.requiredDuringSchedulingIgnoredDuringExecution | nindent 4 }}
  {{- else }}
  requiredDuringSchedulingIgnoredDuringExecution: []
  {{- end }}
podAntiAffinity:
  {{- if .podAntiAffinity.preferredDuringSchedulingIgnoredDuringExecution }}
  preferredDuringSchedulingIgnoredDuringExecution:
    {{- toYaml .podAntiAffinity.preferredDuringSchedulingIgnoredDuringExecution | nindent 4 }}
  {{- else }}
  preferredDuringSchedulingIgnoredDuringExecution: []
  {{- end }}
  {{- if .podAntiAffinity.requiredDuringSchedulingIgnoredDuringExecution }}
  requiredDuringSchedulingIgnoredDuringExecution:
    {{- toYaml .podAntiAffinity.requiredDuringSchedulingIgnoredDuringExecution | nindent 4 }}
  {{- else }}
  requiredDuringSchedulingIgnoredDuringExecution: []
  {{- end }}
{{- end -}}

{{/*
Discoverer selector config
*/}}
{{- define "vald.discoverer.selector" -}}
pod:
  labels:
    app.kubernetes.io/component: agent
    app.kubernetes.io/instance: {{ .chart.Release.Name }}
    {{- if .Values.pod.labels }}
      {{- toYaml .Values.pod.labels | nindent 4 }}
    {{- end }}
  fields:
    status.phase: Running
    {{- if .Values.pod.fields }}
      {{- toYaml .Values.pod.fields | nindent 4 }}
    {{- end }}
node:
  {{- if .Values.node.labels }}
  labels:
    {{- toYaml .Values.node.labels | nindent 4 }}
  {{- else }}
  labels: {}
  {{- end }}
  {{- if .Values.node.fields }}
  fields:
    {{- toYaml .Values.node.fields | nindent 4 }}
  {{- else }}
  fields: {}
  {{- end }}
pod_metrics:
  {{- if .Values.pod_metrics.labels }}
  labels:
    {{- toYaml .Values.pod_metrics.labels | nindent 4 }}
  {{- else }}
  labels: {}
  {{- end }}
  fields:
    containers.name: {{ .agent.name }}
    {{- if .Values.pod_metrics.fields }}
      {{- toYaml .Values.pod_metrics.fields | nindent 4 }}
    {{- end }}
node_metrics:
  {{- if .Values.node_metrics.labels }}
  labels:
    {{- toYaml .Values.node_metrics.labels | nindent 4 }}
  {{- else }}
  labels: {}
  {{- end }}
  {{- if .Values.node_metrics.fields }}
  fields:
    {{- toYaml .Values.node_metrics.fields | nindent 4 }}
  {{- else }}
  fields: {}
  {{- end }}
service:
  {{- if .Values.node_metrics.labels }}
  labels:
    {{- toYaml .Values.service.labels | nindent 4 }}
  {{- else }}
  labels: {}
  {{- end }}
  {{- if .Values.service.fields }}
  fields:
    {{- toYaml .Values.service.fields | nindent 4 }}
  {{- else }}
  fields: {}
  {{- end }}
{{- end -}}

{{/*
Vald index job templates
*/}}
{{- define "vald.index_job" -}}
spec:
  ttlSecondsAfterFinished: {{ .Job.ttlSecondsAfterFinished }}
  template:
    metadata:
      labels:
        {{- include "vald.labels" (dict "Values" .Job "default" .default) | nindent 8 }}
      annotations:
        {{- $pprof := default .default.Values.defaults.server_config.metrics.pprof .Job.server_config.metrics.pprof -}}
        {{- if $pprof.enabled }}
        pyroscope.io/scrape: "true"
        pyroscope.io/application-name: {{ .Job.name }}
        pyroscope.io/profile-cpu-enabled: "true"
        pyroscope.io/profile-mem-enabled: "true"
        pyroscope.io/port: {{ $pprof.port | quote }}
        {{- end }}
    spec:
      {{- if .Job.initContainers }}
      initContainers:
        {{- $initContainers := dict "initContainers" .Job.initContainers "Values" .default.Values "namespace" .default.Release.Namespace -}}
        {{- include "vald.initContainers" $initContainers | trim | nindent 8 }}
        {{- if .Job.securityContext }}
        securityContext:
          {{- toYaml .Job.securityContext | nindent 12 }}
        {{- end }}
      {{- end }}
      {{- if .Job.affinity }}
      affinity:
        {{- include "vald.affinity" .Job.affinity | nindent 8 }}
      {{- end }}
      containers:
        - name: {{ .Job.name }}
          image: "{{ include "vald.image" (dict "registry" .Job.image.registry "globalRegistry" .default.Values.defaults.image.registry "repository" .Job.image.repository "tag" (default .default.Values.defaults.image.tag .Job.image.tag)) }}"
          imagePullPolicy: {{ .Job.image.pullPolicy }}
          volumeMounts:
            - name: {{ .Job.name }}-config
              mountPath: /etc/server/
          {{- $servers := dict "Values" .Job.server_config "default" .default.Values.defaults.server_config -}}
          {{- include "vald.containerPorts" $servers | trim | nindent 10 }}
          {{- if .Job.securityContext }}
          securityContext:
            {{- toYaml .Job.securityContext | nindent 12 }}
          {{- end }}
          {{- if .Job.env }}
          env:
            {{- toYaml .Job.env | nindent 12 }}
            {{- if eq .type "rotator" }}
            - name: {{ include "vald.target_read_replica_envkey" .default }}
              valueFrom:
                fieldRef:
                  fieldPath: metadata.annotations['{{ .Job.target_read_replica_id_annotations_key }}']
            {{- end }}
          {{- end }}
      {{- if .Job.podSecurityContext }}
      securityContext:
        {{- toYaml .Job.podSecurityContext | nindent 8 }}
      {{- end }}
      restartPolicy: OnFailure
      volumes:
        - name: {{ .Job.name }}-config
          configMap:
            defaultMode: 420
            name: {{ .Job.name }}-config
      {{- if .Job.nodeSelector }}
      nodeSelector:
        {{- toYaml .Job.nodeSelector | nindent 8 }}
      {{- end }}
      {{- if .Job.tolerations }}
      tolerations:
        {{- toYaml .Job.tolerations | nindent 8 }}
      {{- end }}
      {{- if .Job.serviceAccountName }}
      serviceAccountName: {{ .Job.serviceAccountName }}
      {{- end }}
{{- end -}}
