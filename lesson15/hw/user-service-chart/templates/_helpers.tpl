{{/*
Имя чарта.
*/}}
{{- define "user-service.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Полное имя объектов.
*/}}
{{- define "user-service.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{/*
Имя и версия чарта.
*/}}
{{- define "user-service.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Метки, общие для подов приложения, Job-а с миграциями и helm test. Селектор
Service дополнительно требует метку component: api, которая есть только у подов
приложения.
*/}}
{{- define "user-service.selectorLabels" -}}
app.kubernetes.io/name: {{ include "user-service.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
Общие метки объектов.
*/}}
{{- define "user-service.labels" -}}
helm.sh/chart: {{ include "user-service.chart" . }}
{{ include "user-service.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
Образ сервиса: он же используется init-контейнерами, Job с миграциями и тестом Helm.
*/}}
{{- define "user-service.image" -}}
{{- printf "%s:%s" .Values.image.repository (.Values.image.tag | default .Chart.AppVersion) }}
{{- end }}

{{/*
Имя Secret с паролями базы данных.
*/}}
{{- define "user-service.secretName" -}}
{{- printf "%s-db-credentials" (include "user-service.fullname" .) }}
{{- end }}

{{/*
Параметры подключения к базе данных без пароля. Берутся из значений подчарта
postgresql, который и создаёт базу, поэтому не могут с ней разойтись.
*/}}
{{- define "user-service.dbConfig" -}}
DB_HOST: {{ required "postgresql.fullnameOverride is required" .Values.postgresql.fullnameOverride | quote }}
DB_PORT: {{ required "postgresql.containerPorts.postgresql is required" .Values.postgresql.containerPorts.postgresql | quote }}
DB_NAME: {{ required "postgresql.auth.database is required" .Values.postgresql.auth.database | quote }}
DB_USER: {{ required "postgresql.auth.username is required" .Values.postgresql.auth.username | quote }}
{{- end }}

{{/*
Проверка того, что подчат и приложение смотрят в один Secret: подчат читает
пароли из postgresql.auth.existingSecret, а создаёт Secret сам чарт.
*/}}
{{- define "user-service.validateCredentials" -}}
{{- $secret := include "user-service.secretName" . -}}
{{- if ne .Values.postgresql.auth.existingSecret $secret -}}
{{- fail (printf "postgresql.auth.existingSecret is %q, but this chart creates the Secret %q: set the value to %q" .Values.postgresql.auth.existingSecret $secret $secret) -}}
{{- end -}}
{{- end }}

{{/*
Init-контейнер, который ждёт, пока база данных начнёт принимать соединения.
*/}}
{{- define "user-service.waitForDatabase" -}}
- name: wait-for-database
  image: {{ include "user-service.image" . }}
  imagePullPolicy: {{ .Values.image.pullPolicy }}
  command: ["/bin/sh", "-c"]
  args:
    - |
      until nc -z -w 2 "${DB_HOST}" "${DB_PORT}"; do
        echo "waiting for database ${DB_HOST}:${DB_PORT}"
        sleep 2
      done
  envFrom:
    - configMapRef:
        name: {{ include "user-service.fullname" . }}-config
  resources:
    requests:
      cpu: 10m
      memory: 16Mi
    limits:
      cpu: 100m
      memory: 64Mi
  securityContext:
    allowPrivilegeEscalation: false
    readOnlyRootFilesystem: true
    capabilities:
      drop:
        - ALL
{{- end }}
