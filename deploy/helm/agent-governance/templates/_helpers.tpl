{{- define "ag.fullname" -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "ag.pgExternal" -}}
{{- if and .Values.postgres.external .Values.postgres.external.enabled -}}true{{- end -}}
{{- end -}}

{{- define "ag.pgHost" -}}
{{- if eq (include "ag.pgExternal" .) "true" -}}
{{- required "postgres.external.host is required when postgres.external.enabled is true" .Values.postgres.external.host -}}
{{- else -}}
{{- printf "%s-postgres" (include "ag.fullname" .) -}}
{{- end -}}
{{- end -}}

{{- define "ag.pgPort" -}}
{{- if and .Values.postgres.external .Values.postgres.external.port -}}
{{- .Values.postgres.external.port -}}
{{- else -}}
5432
{{- end -}}
{{- end -}}

{{- define "ag.pgSSL" -}}
{{- if eq (include "ag.pgExternal" .) "true" -}}
{{- .Values.postgres.external.sslmode | default "require" -}}
{{- else -}}
disable
{{- end -}}
{{- end -}}

{{- define "ag.dbSecret" -}}
{{- if .Values.postgres.existingSecret -}}
{{- .Values.postgres.existingSecret -}}
{{- else -}}
{{- printf "%s-db" (include "ag.fullname" .) -}}
{{- end -}}
{{- end -}}

{{- define "ag.adminURL" -}}
{{- printf "postgres://%s:%s@%s:%s/%s?sslmode=%s" .Values.postgres.user (.Values.postgres.password | urlquery) (include "ag.pgHost" .) (include "ag.pgPort" .) .Values.postgres.database (include "ag.pgSSL" .) -}}
{{- end -}}

{{- define "ag.appURL" -}}
{{- printf "postgres://%s:%s@%s:%s/%s?sslmode=%s" .Values.postgres.appUser (.Values.postgres.appPassword | urlquery) (include "ag.pgHost" .) (include "ag.pgPort" .) .Values.postgres.database (include "ag.pgSSL" .) -}}
{{- end -}}

{{- define "ag.otelEnv" -}}
{{- if and .root.Values.otel .root.Values.otel.enabled }}
- name: OTEL_EXPORTER_OTLP_ENDPOINT
  value: {{ printf "http://%s-otel:4317" (include "ag.fullname" .root) | quote }}
- name: OTEL_SERVICE_NAME
  value: {{ .service | quote }}
{{- end }}
{{- end -}}
