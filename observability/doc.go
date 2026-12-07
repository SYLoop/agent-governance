// Package observability is the product's OpenTelemetry instrumentation.
//
// Traces, metrics, and logs leave a process only after redaction. Span and
// log attributes whose keys name a secret, a prompt, or a tool payload are
// dropped. Other string values pass through contracts/redact. HTTP
// instrumentation records the method, path, and status code. It does not
// record headers, query strings, or bodies.
//
// Install reads OTEL_EXPORTER_OTLP_ENDPOINT. When that is empty the process
// still creates trace ids and drops them locally, so console, API, and
// endpoint can propagate a W3C traceparent without a collector. Set
// OTEL_SDK_DISABLED=true to skip the SDK.
package observability
