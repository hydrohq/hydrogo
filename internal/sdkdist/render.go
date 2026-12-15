package sdkdist

import (
	"bytes"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"text/template"
)

func renderTypeScript(doc openAPIDocument, operations []sdkOperation) ([]byte, error) {
	const source = `// Generated from OpenAPI {{.Version}}. Do not edit.
export type JsonValue = null | boolean | number | string | JsonValue[] | { [key: string]: JsonValue };

export interface HydroAPIErrorBody {
  code: string;
  message: string;
  fields?: Record<string, string>;
  request_id: string;
}

export class HydroAPIError extends Error {
  readonly status: number;
  readonly code: string;
  readonly request_id: string;
  readonly fields: Record<string, string>;

  constructor(status: number, body?: Partial<HydroAPIErrorBody>, fallbackRequestId = "") {
    super(body?.message || "Hydro API request failed: " + status);
    this.name = "HydroAPIError";
    this.status = status;
    this.code = body?.code || "api_error";
    this.request_id = body?.request_id || fallbackRequestId;
    this.fields = body?.fields ? { ...body.fields } : {};
  }
}

export interface HydroRequestOptions {
  signal?: AbortSignal;
  headers?: Record<string, string>;
  token?: string;
}

export interface HydroMutationOptions extends HydroRequestOptions {
  idempotencyKey?: string;
}

export interface HydroSubscribeOptions extends HydroRequestOptions {
  lastEventId?: string;
  onError?: (error: unknown) => void;
}

export interface HydroRequestInit extends RequestInit {
  token?: string;
  idempotencyKey?: string;
}

export interface HydroTransport {
  request<T>(path: string, init?: HydroRequestInit): Promise<T>;
  stream?(path: string, init?: HydroRequestInit): Promise<Response>;
}

function buildRequestInit(method: string, options?: HydroMutationOptions, body?: unknown): HydroRequestInit {
  const init: HydroRequestInit = { method };
  if (options?.signal !== undefined) init.signal = options.signal;
  if (options?.token !== undefined) init.token = options.token;
  if (options?.idempotencyKey !== undefined) init.idempotencyKey = options.idempotencyKey;
  const headers: Record<string, string> = { ...(options?.headers ?? {}) };
  if (body !== undefined) {
    headers["Content-Type"] = "application/json";
    init.body = JSON.stringify(body);
  }
  if (Object.keys(headers).length > 0) {
    init.headers = headers;
  }
  return init;
}

async function parseErrorResponse(response: Response): Promise<HydroAPIError> {
  const fallbackReqId = response.headers.get("x-request-id") ?? "";
  const text = await response.text();
  let errorBody: Partial<HydroAPIErrorBody> | undefined;
  if (text && response.headers.get("content-type")?.includes("json")) {
    try {
      const parsed = JSON.parse(text) as Record<string, unknown>;
      const src = (typeof parsed["error"] === "object" && parsed["error"] !== null ? parsed["error"] : parsed) as Record<string, unknown>;
      errorBody = {
        ...(typeof src["code"] === "string" ? { code: src["code"] } : {}),
        ...(typeof src["message"] === "string" ? { message: src["message"] } : {}),
        ...(typeof src["request_id"] === "string" ? { request_id: src["request_id"] } : {}),
        ...(typeof src["fields"] === "object" && src["fields"] !== null ? { fields: src["fields"] as Record<string, string> } : {}),
      };
    } catch {
      errorBody = { message: text };
    }
  } else if (text) {
    errorBody = { message: text };
  }
  return new HydroAPIError(response.status, errorBody, fallbackReqId);
}

export class FetchTransport implements HydroTransport {
  constructor(private readonly baseUrl = "", private readonly token?: string) {}

  private async execute(path: string, init: HydroRequestInit = {}): Promise<Response> {
    const { token, idempotencyKey, ...fetchInit } = init;
    const headers = new Headers(fetchInit.headers);
    const authToken = token ?? this.token;
    if (authToken) headers.set("Authorization", "Bearer " + authToken);
    if (idempotencyKey) headers.set("Idempotency-Key", idempotencyKey);
    const response = await fetch(this.baseUrl + path, { ...fetchInit, headers });
    if (!response.ok) throw await parseErrorResponse(response);
    return response;
  }

  async request<T>(path: string, init: HydroRequestInit = {}): Promise<T> {
    const response = await this.execute(path, init);
    const text = await response.text();
    if (!text) return undefined as T;
    return (response.headers.get("content-type")?.includes("json") ? JSON.parse(text) : text) as T;
  }

  async stream(path: string, init: HydroRequestInit = {}): Promise<Response> {
    return this.execute(path, init);
  }
}

export type HydroFilterOp = "ne" | "gt" | "gte" | "lt" | "lte" | "in" | "null";
export type HydroFilterValue = string | number | boolean | Partial<Record<HydroFilterOp, string | number | boolean>>;

export interface HydroContentQuery {
  limit?: number;
  offset?: number;
  after?: string;
  sort?: string;
  search?: string;
  locale?: string;
  expand?: string[];
  filter?: Record<string, HydroFilterValue>;
  [key: string]: string | number | boolean | string[] | Record<string, HydroFilterValue> | undefined;
}

export interface HydroContentGetQuery {
  locale?: string;
  expand?: string[];
}

export interface HydroListMetadata {
  limit: number;
  offset?: number;
  total?: number;
  has_more: boolean;
  locale?: string;
  next_cursor?: string;
}

export interface HydroListResponse<T> {
  data: T[];
  metadata: HydroListMetadata;
}

export interface HydroContentEvent<T = JsonValue> {
  action: "create" | "update" | "delete";
  type: string;
  record: T;
}

export interface HydroSearchQuery {
  q: string;
  collections?: string[];
  locale?: string;
  limit?: number;
  offset?: number;
  includeDrafts?: boolean;
}

export interface HydroSearchHit {
  collection_id: string;
  record_id: string;
  locale?: string;
  status: string;
  score: number;
  title: string;
  snippet?: string;
  updated_at: string;
}

export interface HydroSearchResponse {
  data: HydroSearchHit[];
  metadata: { total: number; limit: number; offset: number };
}

export interface HydroRealtimeEvent<T = JsonValue> {
  id: string;
  topic: string;
  time: string;
  data?: T;
}

export interface HydroCollectionClient<T> {
  list(query?: HydroContentQuery, options?: HydroRequestOptions): Promise<HydroListResponse<T>>;
  get(id: string, query?: string | HydroContentGetQuery, options?: HydroRequestOptions): Promise<{ data: T }>;
  create(body: Partial<T>, options?: HydroMutationOptions): Promise<{ data: T }>;
  update(id: string, body: Partial<T>, options?: HydroMutationOptions): Promise<{ data: T }>;
  delete(id: string, options?: HydroMutationOptions): Promise<{ data: { id: string; deleted?: boolean } }>;
  iterate(query?: HydroContentQuery, options?: HydroRequestOptions): AsyncIterableIterator<T>;
  subscribe(onEvent: (event: HydroContentEvent<T>) => void, options?: HydroSubscribeOptions): () => void;
}

function buildContentQueryParams(query?: HydroContentQuery): URLSearchParams {
  const params = new URLSearchParams();
  if (!query) return params;
  for (const [k, v] of Object.entries(query)) {
    if (v === undefined) continue;
    if (k === "expand" && Array.isArray(v)) {
      if (v.length > 0) params.set("expand", v.join(","));
      continue;
    }
    if (k === "filter" && typeof v === "object" && v !== null && !Array.isArray(v)) {
      for (const [field, fval] of Object.entries(v)) {
        if (fval === undefined) continue;
        if (typeof fval === "object" && fval !== null) {
          for (const [op, opVal] of Object.entries(fval)) {
            if (opVal !== undefined) params.set("filter[" + field + "][" + op + "]", String(opVal));
          }
        } else {
          params.set("filter[" + field + "]", String(fval));
        }
      }
      continue;
    }
    params.set(k, String(v));
  }
  return params;
}

function subscribeSSE<T>(
  transport: HydroTransport,
  baseUrl: string,
  clientToken: string | undefined,
  path: string,
  onEvent: (event: T) => void,
  options?: HydroSubscribeOptions,
): () => void {
  const controller = new AbortController();
  if (options?.signal) {
    if (options.signal.aborted) {
      controller.abort(options.signal.reason);
    } else {
      options.signal.addEventListener("abort", () => controller.abort(options.signal?.reason), { once: true });
    }
  }
  const headers = new Headers({ Accept: "text/event-stream", ...(options?.headers ?? {}) });
  if (options?.lastEventId) headers.set("Last-Event-ID", options.lastEventId);
  const authToken = options?.token ?? clientToken;
  if (authToken) headers.set("Authorization", "Bearer " + authToken);
  const init: HydroRequestInit = { method: "GET", headers, signal: controller.signal };
  if (options?.token !== undefined) init.token = options.token;

  void (async () => {
    try {
      // A custom transport without stream() must still reach the configured
      // base URL with the same auth header as request(), never a bare fetch(path).
      const response = transport.stream ? await transport.stream(path, init) : await fetch(baseUrl + path, init);
      if (!response.ok) throw await parseErrorResponse(response);
      const reader = response.body?.getReader();
      if (!reader) return;
      const decoder = new TextDecoder();
      let buffer = "";
      let dataLines: string[] = [];
      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true });
        let newlineIdx: number;
        while ((newlineIdx = buffer.indexOf("\n")) !== -1) {
          const rawLine = buffer.slice(0, newlineIdx);
          buffer = buffer.slice(newlineIdx + 1);
          const line = rawLine.endsWith("\r") ? rawLine.slice(0, -1) : rawLine;
          if (line === "") {
            if (dataLines.length > 0) {
              const payload = dataLines.join("\n");
              dataLines = [];
              try {
                onEvent(JSON.parse(payload) as T);
              } catch {
                // Ignore non-JSON heartbeat/comment frames
              }
            }
          } else if (line.startsWith("data:")) {
            dataLines.push(line.slice(5).trimStart());
          }
        }
      }
    } catch (err) {
      if (!controller.signal.aborted) {
        options?.onError?.(err);
      }
    }
  })();

  return () => controller.abort();
}
{{range .Schemas}}
export type {{.Name}} = {{.Body}};
{{end}}
export interface HydroCollections {
{{range .Collections}}  {{.TSName}}: {{.RecordType}};
{{end}}}
export class HydroClient {
  readonly content: { [K in keyof HydroCollections]: HydroCollectionClient<HydroCollections[K]> };
  readonly realtime: {
    subscribe: (
      channels: string | string[],
      onEvent: (event: HydroRealtimeEvent) => void,
      options?: HydroSubscribeOptions,
    ) => () => void;
  };

  constructor(
    private readonly transport: HydroTransport,
    private readonly baseUrl = "",
    private readonly token?: string,
  ) {
    this.content = {
{{range .Collections}}      {{.TSName}}: this.collection({{.TSName}}),
{{end}}    };
    this.realtime = {
      subscribe: (
        channels: string | string[],
        onEvent: (event: HydroRealtimeEvent) => void,
        options?: HydroSubscribeOptions,
      ): (() => void) => {
        const channelList = Array.isArray(channels) ? channels.join(",") : channels;
        const params = new URLSearchParams({ channels: channelList });
        return subscribeSSE<HydroRealtimeEvent>(
          this.transport,
          this.baseUrl,
          this.token,
          "/api/v1/realtime/events?" + params.toString(),
          onEvent,
          options,
        );
      },
    };
  }

  collection<K extends keyof HydroCollections>(name: K): HydroCollectionClient<HydroCollections[K]> {
    const base = "/api/v1/content/" + encodeURIComponent(String(name));
    const list = (query?: HydroContentQuery, options?: HydroRequestOptions): Promise<HydroListResponse<HydroCollections[K]>> => {
      const params = buildContentQueryParams(query);
      return this.transport.request(base + (params.size ? "?" + params.toString() : ""), buildRequestInit("GET", options));
    };
    return {
      list,
      get: (id: string, query?: string | HydroContentGetQuery, options?: HydroRequestOptions): Promise<{ data: HydroCollections[K] }> => {
        const params = new URLSearchParams();
        if (typeof query === "string") {
          if (query) params.set("locale", query);
        } else if (query) {
          if (query.locale !== undefined) params.set("locale", query.locale);
          if (query.expand && query.expand.length > 0) params.set("expand", query.expand.join(","));
        }
        return this.transport.request(base + "/" + encodeURIComponent(id) + (params.size ? "?" + params.toString() : ""), buildRequestInit("GET", options));
      },
      create: (body: Partial<HydroCollections[K]>, options?: HydroMutationOptions): Promise<{ data: HydroCollections[K] }> =>
        this.transport.request(base, buildRequestInit("POST", options, body)),
      update: (id: string, body: Partial<HydroCollections[K]>, options?: HydroMutationOptions): Promise<{ data: HydroCollections[K] }> =>
        this.transport.request(base + "/" + encodeURIComponent(id), buildRequestInit("PUT", options, body)),
      delete: (id: string, options?: HydroMutationOptions): Promise<{ data: { id: string; deleted?: boolean } }> =>
        this.transport.request(base + "/" + encodeURIComponent(id), buildRequestInit("DELETE", options)),
      iterate: async function* (query: HydroContentQuery = {}, options?: HydroRequestOptions): AsyncIterableIterator<HydroCollections[K]> {
        let after = query.after;
        while (true) {
          const page = await list(after !== undefined ? { ...query, after } : query, options);
          for (const item of page.data) {
            yield item;
          }
          if (!page.metadata.has_more || !page.metadata.next_cursor) {
            break;
          }
          after = page.metadata.next_cursor;
        }
      },
      subscribe: (onEvent: (event: HydroContentEvent<HydroCollections[K]>) => void, options?: HydroSubscribeOptions): (() => void) =>
        subscribeSSE<HydroContentEvent<HydroCollections[K]>>(this.transport, this.baseUrl, this.token, base + "/subscribe", onEvent, options),
    };
  }

  search(query: HydroSearchQuery, options?: HydroRequestOptions): Promise<HydroSearchResponse> {
    const params = new URLSearchParams();
    params.set("q", query.q);
    if (query.collections && query.collections.length > 0) params.set("collections", query.collections.join(","));
    if (query.locale !== undefined) params.set("locale", query.locale);
    if (query.limit !== undefined) params.set("limit", String(query.limit));
    if (query.offset !== undefined) params.set("offset", String(query.offset));
    if (query.includeDrafts !== undefined) params.set("include_drafts", String(query.includeDrafts));
    return this.transport.request<HydroSearchResponse>("/api/v1/search?" + params.toString(), buildRequestInit("GET", options));
  }
{{range .Operations}}{{if not .SSE}}
  {{.Name}}({{.TSArgs}}): Promise<{{.TSReturnType}}> {
    const params = new URLSearchParams();
{{range .QueryParameters}}    if ({{.Name}} !== undefined) params.set({{.TSWireName}}, String({{.Name}}));
{{end}}    const base = {{.TSPath}};
    const path = base + (params.size ? "?" + params.toString() : "");
    return this.transport.request<{{.TSReturnType}}>(path, buildRequestInit("{{.Method}}", options{{if .HasBody}}, body{{end}}));
  }
{{end}}{{end}}{{range .Operations}}{{if .SSE}}
  {{.Name}}(onEvent: (event: {{.EventType}}) => void, options?: HydroSubscribeOptions): () => void {
    const params = new URLSearchParams();
    if (options?.lastEventId !== undefined) params.set("last_event_id", options.lastEventId);
    const base = {{.TSPath}};
    const path = base + (params.size ? "?" + params.toString() : "");
    return subscribeSSE<{{.EventType}}>(this.transport, this.baseUrl, this.token, path, onEvent, options);
  }
{{end}}{{end}}
}

export function createHydroClient(baseUrl = "", token?: string): HydroClient {
  return new HydroClient(new FetchTransport(baseUrl, token), baseUrl, token);
}
`
	model := buildSDKTemplateData(doc, operations)
	return executeTemplate("typescript", source, model)
}

func renderDart(doc openAPIDocument, operations []sdkOperation) ([]byte, error) {
	const source = `// Generated from OpenAPI {{.Version}}. Do not edit.
import 'dart:async';
import 'dart:convert';
import 'dart:io';

abstract interface class HydroTransport {
  Future<T> request<T>(String path, {String method = 'GET', Object? body, required T Function(Object?) decode});
}
class HydroIOTransport implements HydroTransport {
  HydroIOTransport(this.baseUrl, {this.token, HttpClient? client}) : client = client ?? HttpClient();
  final String baseUrl;
  final String? token;
  final HttpClient client;
  @override
  Future<T> request<T>(String path, {String method = 'GET', Object? body, required T Function(Object?) decode}) async {
    final request = await client.openUrl(method, Uri.parse(baseUrl).resolve(path));
    request.headers.set(HttpHeaders.acceptHeader, 'application/json');
    if (token != null && token!.isNotEmpty) request.headers.set(HttpHeaders.authorizationHeader, 'Bearer $token');
    if (body != null) {
      request.headers.contentType = ContentType.json;
      request.write(jsonEncode(body));
    }
    final response = await request.close();
    final text = await utf8.decoder.bind(response).join();
    if (response.statusCode < 200 || response.statusCode >= 300) {
      throw HttpException('Hydro API request failed: ${response.statusCode}', uri: response.request.uri);
    }
    if (text.isEmpty) return decode(null);
    final isJson = response.headers.contentType?.mimeType.toLowerCase().contains('json') ?? false;
    return decode(isJson ? jsonDecode(text) : text);
  }
}
{{range .Schemas}}
class {{.Name}} {
  const {{.Name}}({
    {{.DartConstructor}}
  });
{{range .DartFields}}  final {{.Type}} {{.Name}};
{{end}}  Map<String, Object?> toJson() => { {{.DartEncodeFields}} };
  factory {{.Name}}.fromJson(Map<String, Object?> json) => {{.Name}}({{.DartDecodeFields}});
}
{{end}}

class HydroClient {
  HydroClient(this.transport);
  final HydroTransport transport;
{{range .Operations}}{{if not .SSE}}
  Future<{{.DartReturnType}}> {{.Name}}({
    {{.DartArgs}}
  }) {
    final query = <String, String>{};
{{range .QueryParameters}}    {{if and .Required (not .Nullable)}}query[{{.DartWireName}}] = {{.Name}}.toString();
{{else}}if ({{.Name}} != null) query[{{.DartWireName}}] = {{.Name}}.toString();
{{end}}{{end}}    final suffix = query.isEmpty ? '' : '?' + Uri(queryParameters: query).query;
    return transport.request<{{.DartReturnType}}>({{.DartPath}} + suffix, method: '{{.Method}}'{{if .HasBody}}, body: body{{end}}, decode: {{.DartDecode}});
  }
{{end}}{{end}}
}
`
	return executeTemplate("dart", source, buildSDKTemplateData(doc, operations))
}

type sdkSchema struct {
	Name, Body, DartConstructor, DartDecodeFields, DartEncodeFields string
	DartFields                                                      []sdkDartField
}
type sdkCollection struct {
	TSName, RecordType string
}
type sdkTemplateData struct {
	Version, Title string
	Schemas        []sdkSchema
	Collections    []sdkCollection
	Operations     []sdkOperationData
}
type sdkOperationData struct {
	Name, Method, TSPath, DartPath                                       string
	TSArgs, DartArgs, TSReturnType, DartReturnType, DartDecode, BodyName string
	DartBodyType                                                         string
	Parameters, QueryParameters                                          []sdkParameterData
	HasBody                                                              bool
	NoContent                                                            bool
	IsMutation                                                           bool
	SSE                                                                  bool
	EventType                                                            string
}
type sdkParameterData struct {
	Name, WireName, In       string
	TSWireName, DartWireName string
	TSType, DartType         string
	Required, Nullable       bool
}

func buildSDKTemplateData(doc openAPIDocument, operations []sdkOperation) sdkTemplateData {
	data := sdkTemplateData{Version: doc.Info.Version, Title: doc.Info.Title}
	schemaNames := make([]string, 0, len(doc.Components.Schemas))
	for name := range doc.Components.Schemas {
		schemaNames = append(schemaNames, name)
	}
	sort.Strings(schemaNames)
	for _, name := range schemaNames {
		schemaName := typeName(name)
		data.Schemas = append(data.Schemas, sdkSchema{Name: schemaName, Body: typescriptSchema(doc.Components.Schemas[name]), DartConstructor: dartConstructor(doc.Components.Schemas[name]), DartFields: dartFields(doc.Components.Schemas[name]), DartDecodeFields: dartDecodeFields(doc.Components.Schemas[name]), DartEncodeFields: dartEncodeFields(doc.Components.Schemas[name])})
	}
	pathKeys := make([]string, 0, len(doc.Paths))
	for p := range doc.Paths {
		pathKeys = append(pathKeys, p)
	}
	sort.Strings(pathKeys)
	for _, p := range pathKeys {
		if !strings.HasPrefix(p, "/api/v1/content/") {
			continue
		}
		slug := strings.TrimPrefix(p, "/api/v1/content/")
		if slug == "" || strings.ContainsAny(slug, "/{}") {
			continue
		}
		item := doc.Paths[p]
		recordType := collectionRecordType(item)
		data.Collections = append(data.Collections, sdkCollection{
			TSName:     strconv.Quote(slug),
			RecordType: recordType,
		})
	}
	for _, operation := range operations {
		isMutation := operation.Method == "POST" || operation.Method == "PUT" || operation.Method == "PATCH" || operation.Method == "DELETE"
		item := sdkOperationData{Name: operation.Name, Method: operation.Method, TSReturnType: schemaTypeScript(operation.ReturnSchema), DartReturnType: schemaDart(operation.ReturnSchema), DartDecode: schemaDartDecode(operation.ReturnSchema), NoContent: operation.NoContent, IsMutation: isMutation}
		if operation.NoContent {
			item.TSReturnType = "void"
			item.DartReturnType = "void"
			item.DartDecode = "(value) => null"
		}
		item.TSPath, item.DartPath = clientPath(operation.Path, operation.Parameters)
		item.SSE = operation.SSE
		item.EventType = operation.EventType
		item.HasBody = len(operation.BodySchema) > 0
		if item.HasBody {
			item.BodyName = "body"
			item.DartBodyType = schemaDart(operation.BodySchema)
			if !operation.BodyRequired && !schemaAllowsNull(operation.BodySchema) {
				item.DartBodyType = strings.TrimSuffix(item.DartBodyType, "?") + "?"
			}
		}
		requiredTSArgs := make([]string, 0, len(operation.Parameters)+1)
		optionalTSArgs := make([]string, 0, len(operation.Parameters)+1)
		for _, p := range operation.Parameters {
			tsType := "string"
			dartParamType := "String"
			if len(p.Schema) > 0 {
				tsType = typescriptSchema(p.Schema)
				dartParamType = strings.TrimSuffix(dartType(p.Schema), "?")
				if !p.Required || schemaAllowsNull(p.Schema) {
					dartParamType += "?"
				}
			} else if !p.Required {
				dartParamType += "?"
			}
			arg := sdkParameterData{Name: p.Name, WireName: p.WireName, In: p.In, Required: p.Required, Nullable: schemaAllowsNull(p.Schema), TSWireName: strconv.Quote(p.WireName), DartWireName: strconv.Quote(p.WireName), TSType: tsType, DartType: dartParamType}
			item.Parameters = append(item.Parameters, arg)
			tsArg := p.Name
			if !p.Required {
				tsArg += "?"
			}
			tsArg += ": " + tsType
			if p.Required {
				requiredTSArgs = append(requiredTSArgs, tsArg)
			} else {
				optionalTSArgs = append(optionalTSArgs, tsArg)
			}
			sepDart := ", "
			if item.DartArgs == "" {
				sepDart = ""
			}
			item.DartArgs += sepDart
			if p.Required {
				item.DartArgs += "required "
			}
			item.DartArgs += dartParamType
			item.DartArgs += " " + p.Name
			if p.In == "query" {
				item.QueryParameters = append(item.QueryParameters, arg)
			}
			if p.In == "path" {
				// `clientPath` has already encoded path-template variables.
			}
		}
		if item.HasBody {
			bodyArg := "body"
			if !operation.BodyRequired {
				bodyArg += "?"
			}
			bodyArg += ": " + schemaTypeScript(operation.BodySchema)
			if operation.BodyRequired {
				requiredTSArgs = append(requiredTSArgs, bodyArg)
			} else {
				optionalTSArgs = append(optionalTSArgs, bodyArg)
			}
			if item.DartArgs != "" {
				item.DartArgs += ", "
			}
			if operation.BodyRequired {
				item.DartArgs += "required "
			}
			item.DartArgs += item.DartBodyType + " body"
		}
		if item.IsMutation {
			optionalTSArgs = append(optionalTSArgs, "options?: HydroMutationOptions")
		} else {
			optionalTSArgs = append(optionalTSArgs, "options?: HydroRequestOptions")
		}
		item.TSArgs = strings.Join(append(requiredTSArgs, optionalTSArgs...), ", ")
		data.Operations = append(data.Operations, item)
	}
	return data
}

func collectionRecordType(item openAPIPathItem) string {
	for _, resp := range []openAPIResponse{item.Get.Responses["200"], item.Post.Responses["201"], item.Get.Responses["201"]} {
		for _, media := range resp.Content {
			if len(media.Schema) == 0 {
				continue
			}
			var schema map[string]any
			if json.Unmarshal(media.Schema, &schema) != nil {
				continue
			}
			if ref := schemaRecordRef(schema); ref != "" {
				return typeName(ref)
			}
		}
	}
	return "JsonValue"
}

func schemaRecordRef(schema map[string]any) string {
	refOf := func(v any) string {
		m, _ := v.(map[string]any)
		if m == nil {
			return ""
		}
		ref, _ := m["$ref"].(string)
		return ref
	}
	ref := refOf(schema)
	if ref == "" {
		if oneOf, ok := schema["oneOf"].([]any); ok && len(oneOf) > 0 {
			ref = refOf(oneOf[0])
		}
	}
	if ref == "" {
		if props, ok := schema["properties"].(map[string]any); ok {
			if data, ok := props["data"].(map[string]any); ok {
				ref = refOf(data)
			}
		}
	}
	if ref == "" {
		if props, ok := schema["properties"].(map[string]any); ok {
			if data, ok := props["data"].(map[string]any); ok {
				if items, ok := data["items"].(map[string]any); ok {
					ref = refOf(items)
				}
			}
		}
	}
	if ref == "" {
		return ""
	}
	name := strings.TrimPrefix(ref, "#/components/schemas/")
	if strings.HasSuffix(name, "AggregateList") {
		return "#/components/schemas/" + strings.TrimSuffix(name, "AggregateList") + "Record"
	}
	if strings.HasSuffix(name, "List") {
		return "#/components/schemas/" + strings.TrimSuffix(name, "List") + "Record"
	}
	return ref
}

func clientPath(path string, params []sdkParameter) (string, string) {
	byWire := make(map[string]string, len(params))
	for _, p := range params {
		if p.In == "path" {
			byWire[p.WireName] = p.Name
		}
	}
	var ts, dart []string
	for len(path) > 0 {
		start := strings.IndexByte(path, '{')
		if start < 0 {
			if path != "" {
				ts = append(ts, strconv.Quote(path))
				dart = append(dart, strconv.Quote(path))
			}
			break
		}
		if start > 0 {
			ts = append(ts, strconv.Quote(path[:start]))
			dart = append(dart, strconv.Quote(path[:start]))
		}
		end := strings.IndexByte(path[start:], '}')
		if end < 0 {
			ts = append(ts, strconv.Quote(path[start:]))
			dart = append(dart, strconv.Quote(path[start:]))
			break
		}
		wire := path[start+1 : start+end]
		name, ok := byWire[wire]
		if !ok {
			ts = append(ts, strconv.Quote(path[start:start+end+1]))
			dart = append(dart, strconv.Quote(path[start:start+end+1]))
		} else {
			ts = append(ts, "encodeURIComponent("+name+")")
			dart = append(dart, "Uri.encodeComponent("+name+")")
		}
		path = path[start+end+1:]
	}
	if len(ts) == 0 {
		return `"/"`, `"/"`
	}
	return strings.Join(ts, " + "), strings.Join(dart, " + ")
}

func executeTemplate(name, source string, data any) ([]byte, error) {
	t, err := template.New(name).Parse(source)
	if err != nil {
		return nil, err
	}
	var output bytes.Buffer
	if err := t.Execute(&output, data); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}
