{{- define "ag.fullname" -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "ag.adminURL" -}}
{{- printf "postgres://%s:%s@%s-postgres:5432/%s?sslmode=disable" .Values.postgres.user (.Values.postgres.password | urlquery) (include "ag.fullname" .) .Values.postgres.database -}}
{{- end -}}

{{- define "ag.appURL" -}}
{{- printf "postgres://%s:%s@%s-postgres:5432/%s?sslmode=disable" .Values.postgres.appUser (.Values.postgres.appPassword | urlquery) (include "ag.fullname" .) .Values.postgres.database -}}
{{- end -}}

{{- define "ag.otelEnv" -}}
{{- if and .root.Values.otel .root.Values.otel.enabled }}
- name: OTEL_EXPORTER_OTLP_ENDPOINT
  value: {{ printf "http://%s-otel:4317" (include "ag.fullname" .root) | quote }}
- name: OTEL_SERVICE_NAME
  value: {{ .service | quote }}
{{- end }}
{{- end -}}
