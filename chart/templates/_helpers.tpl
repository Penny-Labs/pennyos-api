{{- define "pennyos-api.fullname" -}}
{{- printf "pennyos-%s" (.Release.Name | replace "." "-") -}}
{{- end -}}

{{- define "pennyos-api.selectorLabels" -}}
app.kubernetes.io/name: {{ .Chart.Name | quote }}
app.kubernetes.io/instance: {{ .Release.Name | quote }}
{{- end -}}
