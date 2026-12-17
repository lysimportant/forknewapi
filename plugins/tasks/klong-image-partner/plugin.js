// Klong AI Official Downstream Async Image Plugin for New API (API v1)
// 小恐龙 API（https://api.klong.lat）官方全系异步画图插件，通过 OpenAI 图片协议（/v1/images/generations、/v1/images/edits）对接上游 /v1/images/tasks。
//
// 快速安装（下游 New API 站长仅需 3 步）：
// 1. 在 New API 管理后台「系统设置 -> 任务插件」确认或启用本内置插件。
// 2. 在「渠道」新建渠道 -> 类型选「任务插件」，绑定「小恐龙画图官方插件」：
//    - 接口地址（Base URL）：https://api.klong.lat（末尾不要加 /v1）
//    - 密钥（API Key）：填入你在 https://api.klong.lat 创建的对应分组令牌（如「画图分组」或「gpt-image」分组）
//    - 模型：使用「获取上游模型」选择模型（如 midjourney-v8.2、nano-banana-3 等）并保存
// 3. 在「模型定价」中按提示单位设置对外售价即可（Midjourney v8.2 按次 requests，其他按张 image_count + 分辨率档位 resolution_tier）。

const DEFAULT_BASE_URL = "https://api.klong.lat";

const MAX_FILE_BYTES = 50 * 1024 * 1024;
const MAX_TOTAL_UPLOAD_BYTES = 100 * 1024 * 1024;
const MAX_N = 10;

const IMAGE_COUNT_FIELD = {
  type: "number",
  unit: "count",
  unitLabel: { en: "image", zh: "张" },
  description: { en: "Image generation unit price", zh: "图片生成单价" },
};

const REQUEST_COUNT_FIELD = {
  type: "number",
  unit: "count",
  unitLabel: { en: "request", zh: "次" },
  description: {
    en: "Image generation request unit price",
    zh: "按次生图单价",
  },
};

function makeTierField(values) {
  const enumLabels = {};
  for (const v of values) {
    enumLabels[v] = { en: v.toUpperCase(), zh: v.toUpperCase() };
  }
  return {
    enum: values,
    enumLabels,
    description: { en: "Output image resolution tier", zh: "输出图片分辨率档位" },
  };
}

const SCHEMA_ALL_4 = {
  image_count: IMAGE_COUNT_FIELD,
  resolution_tier: makeTierField(["1k", "2k", "4k", "8k"]),
};

const SCHEMA_STD_3 = {
  image_count: IMAGE_COUNT_FIELD,
  resolution_tier: makeTierField(["1k", "2k", "4k"]),
};

const SCHEMA_COUNT_ONLY = {
  image_count: IMAGE_COUNT_FIELD,
};

const SCHEMA_REQUEST_ONLY = {
  requests: REQUEST_COUNT_FIELD,
};

export const meta = {
  apiVersion: 1,
  key: "klong-image-partner",
  name: { en: "Klong Image Official", zh: "小恐龙画图官方插件" },
  icon: "Dalle.Color",
  description: {
    en: "Official Klong API async image plugin (/v1/images/tasks) for Midjourney v8.2, Nano Banana, Seedream, Grok, and GPT-Image",
    zh: "小恐龙 API 异步画图插件（/v1/images/tasks），通过标准图片协议支持 Midjourney v8.2、Nano Banana、Seedream、Grok 与 GPT-Image",
  },
  version: "1.2.1",
  website: "https://docs.klong.lat/docs/image/new-api-plugin",
  author: { name: "Klong AI", url: "https://docs.klong.lat" },
  baseUrl: DEFAULT_BASE_URL,
  allowedHosts: ["api.klong.lat", "api.klong-ai.com"],
  upstreams: ["vendor", "new_api"],
  models: [],
  modelRouting: "channel",
  modelDiscovery: { protocol: "openai", path: "/v1/models" },
  fetchMode: "per_task",
  protocols: ["openai_image"],
  requiredCapabilities: ["task-submit-no-retry@1"],
  auth: "api_key",
  usageSchema: SCHEMA_ALL_4,
  usageExamples: [
    { label: "1K · 1张", facts: { image_count: 1, resolution_tier: "1k" } },
    { label: "2K · 1张", facts: { image_count: 1, resolution_tier: "2k" } },
    { label: "4K · 1张", facts: { image_count: 1, resolution_tier: "4k" } },
    { label: "8K · 1张", facts: { image_count: 1, resolution_tier: "8k" } },
  ],
  usageProfiles: [
    {
      modelContains: ["midjourney"],
      schema: SCHEMA_REQUEST_ONLY,
      examples: [{ label: "1次 (4图)", facts: { requests: 1 } }],
    },
    {
      modelContains: ["gpt-image"],
      schema: SCHEMA_COUNT_ONLY,
      examples: [{ label: "1张", facts: { image_count: 1 } }],
    },
    {
      modelContains: ["banana-2", "banana-pro", "gemini-3.1", "gemini-3-pro", "gemini-2.5", "seedream", "grok-imagine-image"],
      schema: SCHEMA_STD_3,
      examples: [
        { label: "1K · 1张", facts: { image_count: 1, resolution_tier: "1k" } },
        { label: "2K · 1张", facts: { image_count: 1, resolution_tier: "2k" } },
        { label: "4K · 1张", facts: { image_count: 1, resolution_tier: "4k" } },
      ],
    },
  ],
};

function isObject(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function trimmed(value) {
  return typeof value === "string" ? value.trim() : "";
}

function requiredString(value, name) {
  const s = trimmed(value);
  if (!s) throw new Error(name + " must be a non-empty string");
  return s;
}

function isMidjourneyModelName(modelName) {
  return /midjourney/i.test(trimmed(modelName));
}

function isGptImageModelName(modelName) {
  return /gpt-image/i.test(trimmed(modelName));
}

function isValidHttpUrl(value) {
  return typeof value === "string" && /^https?:\/\/[^/\s?#@]+(?:[/?][^\s]*)?$/i.test(value.trim());
}

function endpoint(ctx, path) {
  const rawBase = requiredString((ctx && ctx.baseUrl) || DEFAULT_BASE_URL, "baseUrl");
  const cleaned = rawBase.replace(/\/+$/, "").replace(/\/v1$/i, "");
  if (!/^https?:\/\/[^/?#@\s]+(?:\/[^?#\s]*)?$/i.test(cleaned)) {
    throw new Error("Channel baseUrl must be a valid root URL such as https://api.klong.lat");
  }
  return cleaned + path;
}

function authHeaders(ctx) {
  const apiKey = ctx && typeof ctx.apiKey === "string" ? ctx.apiKey.trim() : "";
  const authHeader = ctx && typeof ctx.authHeader === "string" ? ctx.authHeader.trim() : "";
  const key = (apiKey || authHeader).replace(/^Bearer(?:\s+|$)/i, "").trim();
  if (!key) throw new Error("Klong API key is required in channel settings");
  return { Authorization: "Bearer " + key };
}

function parseCountN(value) {
  if (value === undefined || value === null || value === "") return 1;
  const num = Number(value);
  if (!Number.isInteger(num) || num < 1 || num > MAX_N) {
    throw new Error("n must be an integer between 1 and " + MAX_N);
  }
  return num;
}

function detectResolutionTier(body, modelName) {
  const m = trimmed(modelName).toLowerCase();
  if (m.endsWith("-1k")) return "1k";
  if (m.endsWith("-2k")) return "2k";
  const isB3 = m.includes("banana-3") || m.includes("banana3");
  const genCfg = isObject(body.generationConfig) ? body.generationConfig : isObject(body.generation_config) ? body.generation_config : null;
  const imgCfg = genCfg && (isObject(genCfg.imageConfig) ? genCfg.imageConfig : isObject(genCfg.image_config) ? genCfg.image_config : null);
  const nestedSize = imgCfg ? imgCfg.imageSize || imgCfg.image_size : undefined;
  const candidates = [body.image_size, body.imageSize, nestedSize, body.resolution, body.size, body.quality];
  for (const c of candidates) {
    const s = trimmed(c).toLowerCase();
    if (!s) continue;
    if (
      s === "8k" ||
      s === "8192" ||
      s === "image_size_eight_k" ||
      s === "max" ||
      s === "xhigh" ||
      /^([6-9]\d{3}|1\d{4})x\d+$/.test(s) ||
      /^\d+x([6-9]\d{3}|1\d{4})$/.test(s)
    ) {
      return isB3 ? "8k" : "4k";
    }
    if (s === "4k" || s === "4096" || s === "image_size_four_k" || s === "high" || /^([3-5]\d{3})x\d+$/.test(s) || /^\d+x([3-5]\d{3})$/.test(s)) {
      return "4k";
    }
    if (s === "2k" || s === "2048" || s === "image_size_two_k" || s === "medium" || /^(2\d{3})x\d+$/.test(s) || /^\d+x(2\d{3})$/.test(s)) {
      return "2k";
    }
  }
  const promptText = trimmed(body.prompt);
  if (isB3 && /\b8k\b/i.test(promptText)) return "8k";
  if (/\b4k\b/i.test(promptText)) return "4k";
  if (/\b2k\b/i.test(promptText)) return "2k";
  return "1k";
}

function hasAnyReferenceMedia(payload) {
  for (const key of [
    "image",
    "images",
    "image_url",
    "image_urls",
    "reference_images",
    "base64Array",
    "cref",
    "sref",
    "dref",
    "file",
    "files",
    "file_url",
    "video",
    "video_url",
    "youtube_url",
  ]) {
    const val = payload[key];
    if (Array.isArray(val) && val.length > 0) return true;
    if (isObject(val)) return true;
    if (typeof val === "string" && val.trim()) return true;
  }
  return false;
}

function hasAnyImageReference(payload) {
  for (const key of ["image", "images", "image_url", "image_urls", "reference_images", "base64Array", "cref", "sref", "dref"]) {
    const val = payload[key];
    if (Array.isArray(val) && val.length > 0) return true;
    if (isObject(val)) return true;
    if (typeof val === "string" && val.trim()) return true;
  }
  return false;
}

function decodeMultipartOrJson(bodyObj) {
  if (!bodyObj || (bodyObj.kind !== "json" && bodyObj.kind !== "multipart" && bodyObj.kind !== "form")) {
    throw new Error("JSON or multipart/form-data body is required");
  }
  if (bodyObj.kind === "json") {
    if (!isObject(bodyObj.value)) throw new Error("JSON body must be an object");
    return Object.assign({}, bodyObj.value);
  }

  const out = {};
  const fields = isObject(bodyObj.fields) ? bodyObj.fields : {};
  const multiSet = new Set([
    "image",
    "image[]",
    "images",
    "images[]",
    "image_url",
    "image_url[]",
    "image_urls",
    "image_urls[]",
    "reference_images",
    "reference_images[]",
    "sref",
    "sref[]",
    "file",
    "file[]",
    "files",
    "files[]",
    "file_url",
    "file_url[]",
    "video",
    "video[]",
    "video_url",
    "video_url[]",
    "youtube_url",
    "youtube_url[]",
  ]);

  for (const key of Object.keys(fields)) {
    const cleanKey = key.replace(/\[\]$/, "");
    const rawVals = fields[key];
    const vals = Array.isArray(rawVals) ? rawVals : [rawVals];
    if ((multiSet.has(key) && vals.length > 1) || key.endsWith("[]") || vals.length > 1) {
      out[cleanKey] = (Array.isArray(out[cleanKey]) ? out[cleanKey] : []).concat(vals);
    } else if (vals[0] !== undefined) {
      out[cleanKey] = vals[0];
    }
  }

  const files = Array.isArray(bodyObj.files) ? bodyObj.files : [];
  let totalBytes = 0;
  const imgRefs = [];
  const docRefs = [];
  const videoRefs = [];

  for (const f of files) {
    if (!isObject(f) || !trimmed(f.ref)) continue;
    if (f.size !== undefined) {
      const size = Number(f.size);
      if (!Number.isFinite(size) || size <= 0 || size > MAX_FILE_BYTES) {
        throw new Error("Single uploaded file cannot exceed 50 MB");
      }
      totalBytes += size;
      if (totalBytes > MAX_TOTAL_UPLOAD_BYTES) {
        throw new Error("Total uploaded files cannot exceed 100 MB");
      }
    }
    const cleanField = String(f.field || "image")
      .replace(/\[\d*\]$/, "")
      .toLowerCase();
    const defaultName = cleanField === "file" || cleanField === "files" ? "document.pdf" : cleanField === "video" ? "clip.mp4" : "image.png";
    const defaultMime = cleanField === "file" || cleanField === "files" ? "application/pdf" : cleanField === "video" ? "video/mp4" : "image/png";
    const refMarker = {
      klongUploadRef: trimmed(f.ref),
      field: cleanField === "files" ? "file" : cleanField === "images" ? "image" : cleanField,
      filename: trimmed(f.filename) || defaultName,
      mimeType: trimmed(f.mimeType) || defaultMime,
    };
    if (cleanField === "mask") {
      out.mask = refMarker;
    } else if (cleanField === "cref" || cleanField === "dref") {
      out[cleanField] = refMarker;
    } else if (cleanField === "sref") {
      out.sref = out.sref === undefined ? refMarker : (Array.isArray(out.sref) ? out.sref : [out.sref]).concat(refMarker);
    } else if (cleanField === "file" || cleanField === "files") {
      docRefs.push(refMarker);
    } else if (cleanField === "video") {
      videoRefs.push(refMarker);
    } else {
      imgRefs.push(refMarker);
    }
  }

  if (imgRefs.length === 1 && !out.images && !out.image) {
    out.image = imgRefs[0];
  } else if (imgRefs.length > 0) {
    out.images = (Array.isArray(out.images) ? out.images : out.images ? [out.images] : []).concat(imgRefs);
  }
  if (docRefs.length === 1 && !out.files && !out.file) {
    out.file = docRefs[0];
  } else if (docRefs.length > 0) {
    out.files = (Array.isArray(out.files) ? out.files : out.files ? [out.files] : []).concat(docRefs);
  }
  if (videoRefs.length === 1 && !out.video) {
    out.video = videoRefs[0];
  } else if (videoRefs.length > 0) {
    out.video = (Array.isArray(out.video) ? out.video : out.video ? [out.video] : []).concat(videoRefs);
  }
  return out;
}

function normalizeImageRequestBody(rawBody, fallbackModel, operation) {
  if (!isObject(rawBody)) throw new Error("Request body must be an object");
  if (rawBody.stream !== undefined && rawBody.stream !== false && rawBody.stream !== "false") {
    throw new Error("Streaming is not supported; the image response is returned once generated");
  }
  if (rawBody.response_format !== undefined && rawBody.response_format !== "") {
    const fmt = trimmed(rawBody.response_format);
    if (fmt !== "url" && fmt !== "b64_json") {
      throw new Error("response_format must be url or b64_json");
    }
  }

  const model = requiredString(fallbackModel || rawBody.model, "model");
  const isMj = isMidjourneyModelName(model);
  const taskKind = trimmed(rawBody.task).toLowerCase();
  const promptOptional = !isMj && (taskKind === "upscale" || taskKind === "layer_decomposition" || taskKind === "svg_layering");
  const prompt = promptOptional ? trimmed(rawBody.prompt) : requiredString(rawBody.prompt, "prompt");
  const n = parseCountN(rawBody.n);

  if (isMj) {
    if (rawBody.mask !== undefined && rawBody.mask !== null && rawBody.mask !== "") {
      throw new Error("Midjourney v8.2 does not support mask editing");
    }
    if (n !== 1) {
      throw new Error("Midjourney v8.2 outputs 4 images per request; only n=1 is supported");
    }
    const extraFlags = trimmed(rawBody.extra);
    const hasHd =
      rawBody.hd === true ||
      rawBody.hd === "true" ||
      trimmed(rawBody.quality).toLowerCase() === "hd" ||
      /(?:^|\s)--hd(?=$|\s)/i.test(prompt) ||
      /(?:^|\s)--hd(?=$|\s)/i.test(extraFlags);
    const hasDraft =
      rawBody.draft === true || rawBody.draft === "true" || /(?:^|\s)--draft(?=$|\s)/i.test(prompt) || /(?:^|\s)--draft(?=$|\s)/i.test(extraFlags);
    if (hasHd && hasDraft) {
      throw new Error("Midjourney v8.2 does not allow hd and draft together");
    }
  }

  const out = promptOptional && !prompt ? { model } : { model, prompt };
  if (!isMj) {
    out.n = n;
  }

  for (const k of Object.keys(rawBody)) {
    if (k === "model" || k === "prompt" || k === "n" || k === "stream" || k === "response_format") continue;
    const v = rawBody[k];
    if (v === undefined || v === null || v === "") continue;
    if ((k === "size" || k === "aspect_ratio" || k === "aspectRatio" || k === "ratio") && typeof v === "string" && v.trim().toLowerCase() === "auto") {
      continue;
    }
    if (k === "aspectRatio" || k === "ratio") {
      if (out.aspect_ratio === undefined && rawBody.aspect_ratio === undefined) {
        out.aspect_ratio = v;
      }
      continue;
    }
    out[k] = v;
  }

  if (operation === "edit" && !hasAnyImageReference(out)) {
    throw new Error("An image reference is required for image editing");
  }
  return out;
}

function buildPartnerSubmitDescriptor(ctx, normalizedBody) {
  const targetUrl = endpoint(ctx, "/v1/images/tasks");
  const headers = {
    ...authHeaders(ctx),
    Accept: "application/json",
  };
  if (ctx && typeof ctx.publicTaskId === "string" && /^[A-Za-z0-9_-]{1,150}$/.test(ctx.publicTaskId)) {
    headers["Idempotency-Key"] = "klong-img-partner-" + ctx.publicTaskId;
  }

  const fileParts = [];
  const seenRefs = new Set();

  function addFileMarker(marker, fallbackField) {
    const ref = trimmed(marker.klongUploadRef);
    if (!ref || seenRefs.has(ref)) return;
    seenRefs.add(ref);
    const fieldName = trimmed(marker.field) || fallbackField || "image";
    fileParts.push({
      name: fieldName,
      fileRef: ref,
      filename: trimmed(marker.filename) || "upload.bin",
    });
  }

  function stripMarkers(val, keyHint) {
    if (isObject(val) && val.klongUploadRef) {
      addFileMarker(val, keyHint);
      return undefined;
    }
    if (Array.isArray(val)) {
      const rest = [];
      for (const item of val) {
        const cleaned = stripMarkers(item, keyHint);
        if (cleaned !== undefined) rest.push(cleaned);
      }
      return rest.length > 0 ? rest : undefined;
    }
    if (isObject(val)) {
      const copy = {};
      for (const k of Object.keys(val)) {
        const cleaned = stripMarkers(val[k], k === "files" ? "file" : k === "images" ? "image" : k);
        if (cleaned !== undefined) copy[k] = cleaned;
      }
      return copy;
    }
    return val;
  }

  const cleanPayload = stripMarkers(normalizedBody, "") || {};

  if (Array.isArray(ctx && ctx.files)) {
    for (const f of ctx.files) {
      const ref = isObject(f) ? trimmed(f.ref) : "";
      if (!ref || seenRefs.has(ref)) continue;
      seenRefs.add(ref);
      const rawField = String(f.field || "image")
        .replace(/\[\d*\]$/, "")
        .toLowerCase();
      const fieldName = rawField === "files" ? "file" : rawField === "images" ? "image" : rawField || "image";
      const defaultName = fieldName === "file" ? "document.pdf" : fieldName === "video" ? "clip.mp4" : "image.png";
      fileParts.push({
        name: fieldName,
        fileRef: ref,
        filename: trimmed(f.filename) || defaultName,
      });
    }
  }

  if (fileParts.length > 0) {
    const formParts = [];
    for (const [k, v] of Object.entries(cleanPayload)) {
      if (v === undefined || v === null || v === "") continue;
      if (Array.isArray(v)) {
        for (const elem of v) {
          if (elem !== undefined && elem !== null && elem !== "") {
            formParts.push({ name: k, value: typeof elem === "object" ? JSON.stringify(elem) : String(elem) });
          }
        }
      } else if (typeof v === "object") {
        formParts.push({ name: k, value: JSON.stringify(v) });
      } else {
        formParts.push({ name: k, value: String(v) });
      }
    }
    return {
      url: targetUrl,
      method: "POST",
      headers,
      bodyType: "multipart",
      parts: formParts.concat(fileParts),
      noRetry: true,
    };
  }

  return {
    url: targetUrl,
    method: "POST",
    headers: {
      ...headers,
      "Content-Type": "application/json",
    },
    body: cleanPayload,
    noRetry: true,
  };
}

function statusName(value) {
  const s = trimmed(value).toLowerCase();
  const map = {
    queued: "QUEUED",
    pending: "QUEUED",
    submitted: "QUEUED",
    not_start: "QUEUED",
    in_progress: "IN_PROGRESS",
    processing: "IN_PROGRESS",
    running: "IN_PROGRESS",
    completed: "SUCCESS",
    succeeded: "SUCCESS",
    success: "SUCCESS",
    failed: "FAILURE",
    error: "FAILURE",
    cancelled: "FAILURE",
    canceled: "FAILURE",
  };
  return Object.prototype.hasOwnProperty.call(map, s) ? map[s] : "UNKNOWN";
}

function sanitizeErrorText(text) {
  if (typeof text !== "string" || !text.trim()) return "Image generation failed";
  return text.replace(/\s*\(request id:\s*[A-Za-z0-9_-]{8,80}\)/gi, "").slice(0, 500);
}

function unwrapTaskBody(raw) {
  if (isObject(raw) && isObject(raw.data) && (raw.data.id || raw.data.task_id) && !Array.isArray(raw.data)) {
    return raw.data;
  }
  return raw;
}

function extractImageEntries(dataObj) {
  if (!isObject(dataObj) || !Array.isArray(dataObj.data)) return [];
  const out = [];
  for (const item of dataObj.data) {
    if (!isObject(item)) continue;
    const rawUrl = trimmed(item.url || item.imageUrl || item.image_url);
    const hasB64 = typeof item.b64_json === "string" && item.b64_json.trim().length > 0;
    if (!rawUrl && !hasB64) continue;
    if (rawUrl && !isValidHttpUrl(rawUrl)) {
      throw new Error("Klong image task returned an invalid image URL");
    }
    const entry = {};
    if (rawUrl) entry.url = rawUrl;
    if (hasB64) entry.b64_json = item.b64_json.trim();
    if (typeof item.revised_prompt === "string" && item.revised_prompt.trim()) {
      entry.revised_prompt = item.revised_prompt.trim();
    }
    if (typeof item.mime_type === "string" && item.mime_type.trim()) {
      entry.mime_type = item.mime_type.trim();
    }
    if (typeof item.format === "string" && item.format.trim()) {
      entry.format = item.format.trim();
    }
    if (typeof item.layer_index === "number" && Number.isFinite(item.layer_index)) {
      entry.layer_index = item.layer_index;
    }
    if (typeof item.layer_name === "string" && item.layer_name.trim()) {
      entry.layer_name = item.layer_name.trim();
    }
    out.push(entry);
  }
  return out;
}

function usageFactsForRequest(body, modelName) {
  if (isMidjourneyModelName(modelName)) {
    return { requests: 1 };
  }
  const n = parseCountN(body.n);
  if (isGptImageModelName(modelName)) {
    return { image_count: n };
  }
  return {
    image_count: n,
    resolution_tier: detectResolutionTier(body, modelName),
  };
}

export function buildSubmitRequest(ctx) {
  const model = requiredString((ctx && (ctx.upstreamModel || ctx.model)) || (ctx && ctx.requestBody && ctx.requestBody.model), "model");
  const normalized = normalizeImageRequestBody((ctx && ctx.requestBody) || {}, model, ctx && ctx.operation);
  return buildPartnerSubmitDescriptor(ctx, normalized);
}

export function parseSubmitResponse(ctx, response) {
  const status = isObject(response) ? (response.statusCode !== undefined ? response.statusCode : response.status) : 200;
  if (Number.isInteger(status) && (status < 200 || status >= 300)) {
    throw new Error("Upstream Klong image gateway returned HTTP " + status);
  }
  const rawBody = isObject(response) && isObject(response.body) ? response.body : response;
  const body = unwrapTaskBody(rawBody);
  if (!isObject(body)) throw new Error("Invalid async image submission response");
  const taskId = trimmed(body.id || body.task_id);
  if (!taskId || /^\.{1,2}$/.test(taskId)) throw new Error("Async image response did not return a valid task id");
  const reqBody = (ctx && ctx.requestBody) || {};
  const model = (ctx && (ctx.upstreamModel || ctx.model)) || reqBody.model || "";
  const usage = usageFactsForRequest(reqBody, model);
  return {
    taskId,
    taskData: body,
    state: {
      klong_image_partner: {
        model: trimmed(model),
        usage,
      },
    },
  };
}

export function buildQueryRequest(ctx) {
  const taskId = requiredString(ctx && ctx.taskId, "taskId");
  return {
    url: endpoint(ctx, "/v1/images/tasks/" + encodeURIComponent(taskId)),
    method: "GET",
    headers: {
      ...authHeaders(ctx),
      Accept: "application/json",
    },
  };
}

export function parseTaskResult(ctx, value, response) {
  const httpStatus = isObject(response) ? (response.status !== undefined ? response.status : response.statusCode) : 200;
  if (Number.isInteger(httpStatus) && (httpStatus < 200 || httpStatus >= 300)) {
    throw new Error("Upstream Klong image query returned HTTP " + httpStatus);
  }
  const body = unwrapTaskBody(value);
  if (!isObject(body)) {
    return { status: "UNKNOWN", reason: "Invalid async image task payload" };
  }
  if (body.id && ctx && ctx.taskId && String(body.id) !== String(ctx.taskId)) {
    throw new Error("Mismatched Klong image task ID");
  }
  const status = statusName(body.status);
  const result = { status, taskData: body, state: ctx && ctx.state };
  if (status === "SUCCESS") {
    const entries = extractImageEntries(body);
    if (!entries.length) {
      throw new Error("Klong image task completed without valid image output");
    }
    result.progress = "100%";
    if (entries[0].url) {
      result.url = entries[0].url;
    }
  } else if (status === "FAILURE") {
    const errObj = isObject(body.error) ? body.error : {};
    result.progress = "100%";
    result.reason = sanitizeErrorText(errObj.message || body.fail_reason || body.message || "Image generation failed");
  } else if (typeof body.progress === "string" && /^\d{1,3}%$/.test(body.progress)) {
    result.progress = body.progress;
  }
  return result;
}

export function extractUsage(ctx) {
  const body = (ctx && ctx.requestBody) || {};
  const model = requiredString((ctx && (ctx.upstreamModel || ctx.model)) || body.model, "model");
  normalizeImageRequestBody(body, model, ctx && ctx.operation);
  if (ctx && ctx.usagePurpose === "billing_ratios") return {};
  return usageFactsForRequest(body, model);
}

export function extractUsageOnSubmit(ctx) {
  return extractUsage(ctx);
}

export function extractUsageOnComplete(task, result, data) {
  if (!result || result.status !== "SUCCESS") {
    return {};
  }
  const storedState = isObject(task) && isObject(task.state) && isObject(task.state.klong_image_partner) ? task.state.klong_image_partner : {};
  const storedUsage = isObject(storedState.usage) ? storedState.usage : {};
  const modelName = trimmed((task && (task.upstreamModel || task.model)) || storedState.model || "");
  if (isMidjourneyModelName(modelName)) {
    return { requests: 1 };
  }
  const rawSnap = isObject(data) ? data : isObject(task) && isObject(task.data) ? task.data : {};
  const snap = unwrapTaskBody(rawSnap);
  const entries = extractImageEntries(snap);
  const actualCount = entries.length > 0 ? entries.length : Number((isObject(snap) && snap.image_count) || storedUsage.image_count || 1);
  if (isGptImageModelName(modelName)) {
    return { image_count: actualCount };
  }
  return {
    image_count: actualCount,
    resolution_tier: storedUsage.resolution_tier || "1k",
  };
}

export const protocols = {
  openai_image: {
    decodeRequest(ctx) {
      const model = requiredString((ctx && (ctx.upstreamModel || ctx.model)) || "", "model");
      const raw = decodeMultipartOrJson(ctx && ctx.body);
      const normalized = normalizeImageRequestBody(raw, model, ctx && ctx.operation);
      const isEdit = (ctx && ctx.operation === "edit") || hasAnyReferenceMedia(normalized);
      return {
        kind: "submit",
        model: (ctx && ctx.model) || model,
        action: isEdit ? "image_edit" : "image_generation",
        requestBody: normalized,
      };
    },
    render(_ctx, task) {
      const raw = isObject(task && task.data) ? unwrapTaskBody(task.data) : {};
      const entries = extractImageEntries(raw);
      if (!entries.length) {
        throw new Error("Klong image task completed without valid image output");
      }
      const response = { data: entries };
      if (isValidHttpUrl(raw.grid_image_url)) {
        response.grid_image_url = raw.grid_image_url.trim();
      }
      return response;
    },
  },
};
