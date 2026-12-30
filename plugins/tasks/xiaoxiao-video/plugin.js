/**
 * 笑笑中转（xiaoxiao.lat）统一视频异步任务协议插件（宿主 openai_video 协议）。
 *
 * 接口约定（依据 https://xiaoxiao.lat/about?v=20261213 与 /v1/models/catalog）：
 *   提交视频：POST /v1/videos
 *   查询任务：GET  /v1/videos/{id}
 *   获取视频：优先读取任务响应中的 video_url，缺失时回退 GET|HEAD /v1/videos/{id}/content
 *
 * 兼容标准 OpenAI 视频请求与 Canvas 下发的 metadata.content / metadata.resolution /
 * metadata.ratio 参数结构；参考素材仅接收公网可访问的 HTTP(S) 直链，不接收本地二进制上传
 * 或 Base64 data URL。
 *
 * 模型通过 channel + GET /v1/models 动态发现，不维护静态白名单；上游模型 ID 按原始大小写
 * 原样透传。计费用量统一上报 7 字段 + 7 档大写分辨率，具体定价由管理员在 New API 配置。
 */

const DEFAULT_BASE_URL = "https://xiaoxiao.lat";
const MIN_SECONDS = 1;
const MAX_SECONDS = 3600;
const MAX_INPUT_MEDIA = 128;
const DEFAULT_BILLING_SECONDS = 5;
const DEFAULT_BILLING_RESOLUTION = "720P";

const BILLING_RESOLUTIONS = ["360P", "480P", "720P", "768P", "1080P", "2K", "4K"];

/** 文档明确以 aspect_ratio 接收画幅的模型（大小写不敏感匹配；不影响线上传输的原始 ID）。 */
const ASPECT_RATIO_MODELS = new Set(["pixverse-v7", "sd2.0-fast满血"]);

const FIRST_FRAME_FIELDS = [
  "first_frame",
  "first_frame_url",
  "firstFrame",
  "start_frame",
  "start_image_url",
  "first_image",
  "image",
  "image_url",
  "input_reference",
];
const LAST_FRAME_FIELDS = [
  "last_frame",
  "last_frame_url",
  "lastFrame",
  "end_frame",
  "end_image_url",
  "last_image",
];
const IMAGE_LIST_FIELDS = [
  "images",
  "image_urls",
  "reference_images",
  "referenceImages",
  "reference_image_urls",
  "reference_image",
];
const VIDEO_LIST_FIELDS = [
  "videos",
  "video_urls",
  "reference_videos",
  "referenceVideos",
  "reference_video_urls",
];
const AUDIO_LIST_FIELDS = [
  "audios",
  "audio_urls",
  "reference_audios",
  "referenceAudios",
  "reference_audio_urls",
];
const SECONDS_FIELDS = ["seconds", "duration", "duration_seconds", "durationSeconds", "video_duration"];
const RATIO_FIELDS = ["ratio", "aspect_ratio"];
const RESOLUTION_FIELDS = ["resolution", "video_resolution", "videoResolution"];

const REQUEST_FIELDS = new Set(
  [
    "model",
    "prompt",
    "size",
    "quality",
    "n",
    "references",
    "metadata",
  ].concat(
    FIRST_FRAME_FIELDS,
    LAST_FRAME_FIELDS,
    IMAGE_LIST_FIELDS,
    VIDEO_LIST_FIELDS,
    AUDIO_LIST_FIELDS,
    SECONDS_FIELDS,
    RATIO_FIELDS,
    RESOLUTION_FIELDS,
  ),
);

const METADATA_ARRAY_FIELDS = new Set(
  ["images", "image_urls", "reference_images", "referenceImages", "reference_image_urls", "videos", "video_urls", "reference_videos", "referenceVideos", "reference_video_urls", "audios", "audio_urls", "reference_audios", "referenceAudios", "reference_audio_urls", "references"],
);
const METADATA_TRANSPORT_KEYS = new Set([
  "content",
  "ratio",
  "aspect_ratio",
  "resolution",
  "seconds",
  "duration",
  "quality",
  "omni_reference_task_type",
  "first_frame",
  "last_frame",
  "images",
  "image_urls",
  "reference_images",
  "videos",
  "reference_videos",
  "audios",
  "reference_audios",
]);
const NUMERIC_FORM_FIELDS = new Set(SECONDS_FIELDS.concat(["n"]));
const NON_REFERENCE_ROLES = new Set(["first_frame", "last_frame", "control", "control_audio", "audio_control"]);
const CONTROL_AUDIO_ROLES = new Set(["control", "control_audio", "audio_control"]);

export const meta = {
  apiVersion: 1,
  key: "xiaoxiao-video",
  name: "笑笑中转视频",
  description: {
    en: "Xiaoxiao relay unified video generation plugin",
    zh: "笑笑中转（xiaoxiao.lat）统一视频生成插件",
  },
  version: "1.0.0",
  author: { name: "custom" },
  website: "https://xiaoxiao.lat/about",
  baseUrl: DEFAULT_BASE_URL,
  allowedHosts: ["xiaoxiao.lat:443", "api.xiaoxiao.lat:443"],
  upstreams: ["vendor", "new_api"],
  models: [],
  modelRouting: "channel",
  modelDiscovery: { protocol: "openai", path: "/v1/models" },
  fetchMode: "per_task",
  requiredCapabilities: ["task-submit-no-retry@1"],
  protocols: ["openai_video"],
  usageSchema: {
    count: {
      type: "number",
      unit: "count",
      unitLabel: { en: "video", zh: "条" },
      description: { en: "Video generation unit price", zh: "视频生成单价" },
    },
    seconds: {
      type: "number",
      unit: "second",
      description: { en: "Video generation unit price", zh: "视频生成单价" },
    },
    resolution: {
      enum: BILLING_RESOLUTIONS,
      enumLabels: {
        "360P": { en: "360P", zh: "360P" },
        "480P": { en: "480P", zh: "480P" },
        "720P": { en: "720P", zh: "720P" },
        "768P": { en: "768P", zh: "768P" },
        "1080P": { en: "1080P", zh: "1080P" },
        "2K": { en: "2K", zh: "2K" },
        "4K": { en: "4K", zh: "4K" },
      },
      description: { en: "Output video resolution", zh: "输出视频分辨率" },
    },
    input_images: {
      type: "number",
      unit: "count",
      unitLabel: { en: "image", zh: "张" },
      description: { en: "Input image unit price", zh: "输入图片单价" },
    },
    input_videos: {
      type: "number",
      unit: "count",
      unitLabel: { en: "video", zh: "段" },
      description: { en: "Input video unit price", zh: "输入视频单价" },
    },
    input_audios: {
      type: "number",
      unit: "count",
      unitLabel: { en: "audio", zh: "段" },
      description: { en: "Input audio unit price", zh: "输入音频单价" },
    },
    input_video_seconds: {
      type: "number",
      unit: "second",
      description: { en: "Input video unit price", zh: "输入视频单价" },
    },
  },
  usageExamples: BILLING_RESOLUTIONS.map(function (resolution) {
    return {
      label: resolution + " · 5s",
      facts: {
        count: 1,
        seconds: 5,
        resolution: resolution,
        input_images: 0,
        input_videos: 0,
        input_audios: 0,
        input_video_seconds: 0,
      },
    };
  }).concat([
    {
      label: "720P · 5s · ref",
      facts: {
        count: 1,
        seconds: 5,
        resolution: "720P",
        input_images: 1,
        input_videos: 1,
        input_audios: 1,
        input_video_seconds: 5,
      },
    },
  ]),
};

function fail(message) {
  throw new Error(message);
}

function isObject(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function clone(value) {
  return JSON.parse(JSON.stringify(value));
}

function trimmed(value) {
  return typeof value === "string" ? value.trim() : "";
}

function apiBase(ctx) {
  const raw = trimmed(ctx && ctx.baseUrl) || DEFAULT_BASE_URL;
  return raw.replace(/\/+$/, "").replace(/\/v1$/i, "");
}

function billingResolution(value) {
  const key = trimmed(value).toLowerCase();
  switch (key) {
    case "360p":
    case "360":
      return "360P";
    case "480p":
    case "480":
    case "sd":
      return "480P";
    case "608p":
    case "608":
    case "720p":
    case "720":
    case "hd":
      return "720P";
    case "768p":
    case "768":
      return "768P";
    case "960p":
    case "960":
    case "1080p":
    case "1080":
    case "1088p":
    case "1088":
    case "fhd":
      return "1080P";
    case "1440p":
    case "1440":
    case "2k":
      return "2K";
    case "2160p":
    case "2160":
    case "4k":
      return "4K";
    default:
      return "";
  }
}

function billingResolutionFromSize(size) {
  const match = /^([0-9]{2,5})x([0-9]{2,5})$/i.exec(trimmed(size));
  if (!match) return "";
  const shortEdge = Math.min(Number(match[1]), Number(match[2]));
  if (shortEdge >= 2000) return "4K";
  if (shortEdge >= 1400) return "2K";
  if (shortEdge >= 960) return "1080P";
  if (shortEdge >= 750) return "768P";
  if (shortEdge >= 600) return "720P";
  if (shortEdge >= 400) return "480P";
  if (shortEdge >= 320) return "360P";
  return "";
}

function mediaURL(value, field) {
  const url = trimmed(value);
  if (!url) fail(field + " must be a public HTTP(S) URL");
  if (/^data:/i.test(url)) {
    fail("Xiaoxiao does not accept Base64 data URLs in " + field + "; please provide a public HTTP(S) URL");
  }
  if (!/^https?:\/\/[^/?#@\s]+(?:[/?#][^\s]*)?$/i.test(url)) {
    fail(field + " must be a public HTTP(S) URL");
  }
  const authority = url.replace(/^https?:\/\//i, "").split(/[/?#]/)[0];
  let host = authority.toLowerCase();
  if (host.charAt(0) === "[") {
    const closeIdx = host.indexOf("]");
    host = closeIdx >= 0 ? host.slice(1, closeIdx) : host;
  } else {
    host = host.split(":")[0];
  }
  if (
    host === "localhost" ||
    host === "0.0.0.0" ||
    host === "::1" ||
    host === "::" ||
    host.indexOf(".") < 0 ||
    host.endsWith(".localhost") ||
    host.endsWith(".local") ||
    host.startsWith("127.") ||
    host.startsWith("10.") ||
    host.startsWith("192.168.") ||
    host.startsWith("169.254.") ||
    /^172\.(1[6-9]|2[0-9]|3[0-1])\./.test(host)
  ) {
    fail(field + " must be a public HTTP(S) URL");
  }
  return url;
}

function extractNestedURL(item, nestedKey) {
  if (typeof item === "string") return item;
  if (!isObject(item)) return "";
  if (nestedKey && isObject(item[nestedKey]) && typeof item[nestedKey].url === "string") {
    return item[nestedKey].url;
  }
  if (nestedKey && typeof item[nestedKey] === "string") {
    return item[nestedKey];
  }
  if (typeof item.url === "string") return item.url;
  return "";
}

function conflictURL(current, next, label) {
  if (current && current !== next) fail(label + " conflicts with another reference");
  return next;
}

function parseSeconds(value, field) {
  let seconds;
  if (typeof value === "number") {
    seconds = value;
  } else if (typeof value === "string") {
    const text = value.trim();
    if (!/^[0-9]{1,4}$/.test(text)) fail(field + " must be an integer between 1 and 3600");
    seconds = Number(text);
  } else {
    fail(field + " must be an integer between 1 and 3600");
  }
  if (!Number.isInteger(seconds) || seconds < MIN_SECONDS || seconds > MAX_SECONDS) {
    fail(field + " must be an integer between 1 and 3600");
  }
  return seconds;
}

function parseOptionalDuration(value, field) {
  if (value === undefined || value === null || value === "") return undefined;
  const num = Number(value);
  if (!Number.isFinite(num) || num < 0 || num > MAX_SECONDS) {
    fail(field + " must be a number between 0 and 3600");
  }
  return num;
}

function parseRatio(value, field) {
  const text = trimmed(value);
  const lower = text.toLowerCase();
  if (lower === "auto" || lower === "adaptive") return lower;
  if (!/^[1-9][0-9]{0,3}:[1-9][0-9]{0,3}$/.test(text)) {
    fail(field + " must be a ratio like 16:9 or adaptive");
  }
  return text;
}

function parseResolution(value, field) {
  const text = trimmed(value);
  if (!text || !/^\S{1,32}$/.test(text)) {
    fail(field + " must be a resolution tier like 720p");
  }
  return text.toLowerCase();
}

function parseSize(value, field) {
  const text = trimmed(value);
  if (!/^[0-9]{2,5}x[0-9]{2,5}$/i.test(text)) {
    fail(field + " must be a pixel size like 1280x720");
  }
  return text;
}

function parseQuality(value, field) {
  const text = trimmed(value);
  if (!text) fail(field + " must be a non-empty string");
  return text;
}

function collectScalar(source, field, aliases, parser) {
  let value;
  for (let i = 0; i < aliases.length; i += 1) {
    const alias = aliases[i];
    if (source[alias] === undefined || source[alias] === null) continue;
    const parsed = parser(source[alias], alias);
    if (value !== undefined && value !== parsed) fail(alias + " conflicts with " + field);
    value = parsed;
  }
  return value;
}

function asArray(value, field) {
  if (value === undefined || value === null) return [];
  if (typeof value === "string") {
    const text = value.trim();
    if (!text) return [];
    if (text.charAt(0) === "[") {
      try {
        const parsed = JSON.parse(text);
        if (!Array.isArray(parsed)) fail(field + " must be an array of HTTP(S) URLs");
        return parsed;
      } catch (_err) {
        fail(field + " must be a valid JSON array");
      }
    }
    return [text];
  }
  if (!Array.isArray(value)) fail(field + " must be an array of HTTP(S) URLs");
  return value;
}

function normalizeMediaItem(item, field, nestedKey) {
  if (typeof item === "string") {
    return { url: mediaURL(item, field), role: "" };
  }
  if (!isObject(item)) fail(field + " items must be URL strings or objects");
  const rawUrl = extractNestedURL(item, nestedKey);
  const url = mediaURL(rawUrl, field);
  const role = trimmed(item.role).toLowerCase();
  const nested = nestedKey && isObject(item[nestedKey]) ? item[nestedKey] : {};
  const rawDur =
    nested.duration_seconds !== undefined
      ? nested.duration_seconds
      : nested.durationSeconds !== undefined
        ? nested.durationSeconds
        : nested.duration !== undefined
          ? nested.duration
          : item.duration_seconds !== undefined
            ? item.duration_seconds
            : item.durationSeconds !== undefined
              ? item.durationSeconds
              : item.duration;
  const entry = { url: url, role: role };
  const dur = parseOptionalDuration(rawDur, field + ".duration_seconds");
  if (dur !== undefined) entry.duration_seconds = dur;
  return entry;
}

function pushUniqueMedia(list, entry) {
  if (!entry || !entry.url) return;
  for (let i = 0; i < list.length; i += 1) {
    if (list[i].url === entry.url && list[i].role === entry.role) {
      if (list[i].duration_seconds === undefined && entry.duration_seconds !== undefined) {
        list[i].duration_seconds = entry.duration_seconds;
      }
      return;
    }
  }
  list.push(entry);
}

function unpackFrameFromItem(target, item, kind, field) {
  const entry = normalizeMediaItem(item, field, kind);
  if (kind === "image_url") {
    if (entry.role === "first_frame") {
      target.firstFrame = conflictURL(target.firstFrame, entry.url, "first frame");
      return;
    }
    if (entry.role === "last_frame") {
      target.lastFrame = conflictURL(target.lastFrame, entry.url, "last frame");
      return;
    }
    pushUniqueMedia(target.images, entry);
    return;
  }
  if (kind === "video_url") {
    pushUniqueMedia(target.videos, entry);
    return;
  }
  if (kind === "audio_url") {
    pushUniqueMedia(target.audios, entry);
  }
}

function collectListMedia(source, aliases, kind, targetList) {
  for (let i = 0; i < aliases.length; i += 1) {
    const alias = aliases[i];
    if (source[alias] === undefined || source[alias] === null) continue;
    const list = asArray(source[alias], alias);
    for (let j = 0; j < list.length; j += 1) {
      const entry = normalizeMediaItem(list[j], alias, kind);
      pushUniqueMedia(targetList, entry);
    }
  }
}

function collectReferencesArray(references, target) {
  const list = asArray(references, "references");
  for (let i = 0; i < list.length; i += 1) {
    const item = list[i];
    if (!isObject(item)) fail("references items must be objects");
    const type = trimmed(item.type).toLowerCase() || "image";
    if (type === "video") {
      unpackFrameFromItem(target, item, "video_url", "references");
    } else if (type === "audio") {
      unpackFrameFromItem(target, item, "audio_url", "references");
    } else if (type === "image") {
      unpackFrameFromItem(target, item, "image_url", "references");
    } else {
      fail("unsupported references item type: " + type);
    }
  }
}

function unpackMetadata(source, target) {
  const rawMeta = source.metadata;
  if (rawMeta === undefined || rawMeta === null) return undefined;
  let metaObj = rawMeta;
  if (typeof metaObj === "string") {
    const text = metaObj.trim();
    if (!text) return undefined;
    try {
      metaObj = JSON.parse(text);
    } catch (_err) {
      fail("metadata must be a valid JSON object");
    }
  }
  if (!isObject(metaObj)) fail("metadata must be an object");

  const textParts = [];
  if (metaObj.content !== undefined) {
    if (!Array.isArray(metaObj.content)) fail("metadata.content must be an array");
    for (let i = 0; i < metaObj.content.length; i += 1) {
      const item = metaObj.content[i];
      if (!isObject(item)) fail("metadata.content must contain objects");
      const type = trimmed(item.type);
      if (type === "text") {
        if (typeof item.text !== "string") fail("metadata.content text must be a string");
        if (item.text.trim()) textParts.push(item.text.trim());
        continue;
      }
      if (type === "image_url" || type === "video_url" || type === "audio_url") {
        unpackFrameFromItem(target, item, type, "metadata.content." + type);
        continue;
      }
      fail("unsupported metadata.content item type: " + type);
    }
  }

  if (textParts.length > 0) {
    const combinedText = textParts.join("\n");
    const topPrompt = trimmed(source.prompt);
    if (topPrompt && topPrompt !== combinedText) {
      fail("metadata.content text must match prompt");
    }
    if (!topPrompt) source.prompt = combinedText;
  }

  if (metaObj.ratio !== undefined && metaObj.ratio !== null) {
    const mr = parseRatio(metaObj.ratio, "metadata.ratio");
    if (source.ratio !== undefined && source.ratio !== null && parseRatio(source.ratio, "ratio") !== mr) {
      fail("metadata.ratio conflicts with ratio");
    }
    if (source.ratio === undefined || source.ratio === null) source.ratio = mr;
  }
  if (metaObj.aspect_ratio !== undefined && metaObj.aspect_ratio !== null) {
    const mar = parseRatio(metaObj.aspect_ratio, "metadata.aspect_ratio");
    if (
      source.aspect_ratio !== undefined &&
      source.aspect_ratio !== null &&
      parseRatio(source.aspect_ratio, "aspect_ratio") !== mar
    ) {
      fail("metadata.aspect_ratio conflicts with aspect_ratio");
    }
    if (source.aspect_ratio === undefined || source.aspect_ratio === null) source.aspect_ratio = mar;
  }
  if (metaObj.resolution !== undefined && metaObj.resolution !== null) {
    const mres = parseResolution(metaObj.resolution, "metadata.resolution");
    if (
      source.resolution !== undefined &&
      source.resolution !== null &&
      parseResolution(source.resolution, "resolution") !== mres
    ) {
      fail("metadata.resolution conflicts with resolution");
    }
    if (source.resolution === undefined || source.resolution === null) source.resolution = mres;
  }
  if (metaObj.quality !== undefined && metaObj.quality !== null) {
    const mq = parseQuality(metaObj.quality, "metadata.quality");
    if (source.quality !== undefined && source.quality !== null && parseQuality(source.quality, "quality") !== mq) {
      fail("metadata.quality conflicts with quality");
    }
    if (source.quality === undefined || source.quality === null) source.quality = mq;
  }
  if (
    metaObj.seconds !== undefined &&
    metaObj.seconds !== null &&
    metaObj.duration !== undefined &&
    metaObj.duration !== null &&
    parseSeconds(metaObj.seconds, "metadata.seconds") !== parseSeconds(metaObj.duration, "metadata.duration")
  ) {
    fail("metadata.seconds conflicts with metadata.duration");
  }
  const metaSec =
    metaObj.seconds !== undefined && metaObj.seconds !== null
      ? metaObj.seconds
      : metaObj.duration !== undefined && metaObj.duration !== null
        ? metaObj.duration
        : undefined;
  if (metaSec !== undefined) {
    const parsedMetaSec = parseSeconds(metaSec, "metadata.seconds");
    const topSec = collectScalar(source, "seconds", SECONDS_FIELDS, parseSeconds);
    if (topSec !== undefined && topSec !== parsedMetaSec) {
      fail("metadata.seconds conflicts with seconds");
    }
    if (topSec === undefined) source.seconds = parsedMetaSec;
  }

  if (metaObj.first_frame !== undefined && metaObj.first_frame !== null) {
    const ff = mediaURL(extractNestedURL(metaObj.first_frame, "image_url"), "metadata.first_frame");
    target.firstFrame = conflictURL(target.firstFrame, ff, "first frame");
  }
  if (metaObj.last_frame !== undefined && metaObj.last_frame !== null) {
    const lf = mediaURL(extractNestedURL(metaObj.last_frame, "image_url"), "metadata.last_frame");
    target.lastFrame = conflictURL(target.lastFrame, lf, "last frame");
  }
  collectListMedia(metaObj, ["images", "image_urls", "reference_images"], "image_url", target.images);
  collectListMedia(metaObj, ["videos", "reference_videos"], "video_url", target.videos);
  collectListMedia(metaObj, ["audios", "reference_audios"], "audio_url", target.audios);

  const rest = {};
  const keys = Object.keys(metaObj);
  for (let i = 0; i < keys.length; i += 1) {
    const key = keys[i];
    if (METADATA_TRANSPORT_KEYS.has(key)) continue;
    rest[key] = clone(metaObj[key]);
  }
  return Object.keys(rest).length > 0 ? rest : undefined;
}

function normalizeRequest(request) {
  if (!isObject(request)) fail("video request body must be a JSON object");
  const fields = Object.keys(request);
  for (let i = 0; i < fields.length; i += 1) {
    if (!REQUEST_FIELDS.has(fields[i])) {
      fail("unsupported video request field: " + fields[i]);
    }
  }
  const source = clone(request);
  if (source.model !== undefined && typeof source.model !== "string") {
    fail("model must be a string");
  }

  const target = {
    firstFrame: "",
    lastFrame: "",
    images: [],
    videos: [],
    audios: [],
  };

  const metadataRest = unpackMetadata(source, target);

  const prompt = trimmed(source.prompt);
  if (!prompt) fail("prompt is required");

  for (let i = 0; i < FIRST_FRAME_FIELDS.length; i += 1) {
    const field = FIRST_FRAME_FIELDS[i];
    if (source[field] === undefined || source[field] === null) continue;
    const url = mediaURL(extractNestedURL(source[field], "image_url"), field);
    target.firstFrame = conflictURL(target.firstFrame, url, "first frame");
  }
  for (let i = 0; i < LAST_FRAME_FIELDS.length; i += 1) {
    const field = LAST_FRAME_FIELDS[i];
    if (source[field] === undefined || source[field] === null) continue;
    const url = mediaURL(extractNestedURL(source[field], "image_url"), field);
    target.lastFrame = conflictURL(target.lastFrame, url, "last frame");
  }

  collectListMedia(source, IMAGE_LIST_FIELDS, "image_url", target.images);
  collectListMedia(source, VIDEO_LIST_FIELDS, "video_url", target.videos);
  collectListMedia(source, AUDIO_LIST_FIELDS, "audio_url", target.audios);
  if (source.references !== undefined && source.references !== null) {
    collectReferencesArray(source.references, target);
  }

  const seconds = collectScalar(source, "seconds", SECONDS_FIELDS, parseSeconds);
  const ratio = collectScalar(source, "ratio", RATIO_FIELDS, parseRatio);
  const resolution = collectScalar(source, "resolution", RESOLUTION_FIELDS, parseResolution);
  const size = source.size !== undefined && source.size !== null ? parseSize(source.size, "size") : undefined;
  const quality =
    source.quality !== undefined && source.quality !== null ? parseQuality(source.quality, "quality") : undefined;

  if (source.n !== undefined && source.n !== null) {
    const count = parseSeconds(source.n, "n");
    if (count !== 1) fail("n must be 1");
  }

  const parsed = {
    prompt: prompt,
    images: target.images,
    videos: target.videos,
    audios: target.audios,
  };
  if (target.firstFrame) parsed.firstFrame = target.firstFrame;
  if (target.lastFrame) parsed.lastFrame = target.lastFrame;
  if (seconds !== undefined) parsed.seconds = seconds;
  if (ratio !== undefined) parsed.ratio = ratio;
  if (resolution !== undefined) parsed.resolution = resolution;
  if (size !== undefined) parsed.size = size;
  if (quality !== undefined) parsed.quality = quality;
  if (metadataRest !== undefined) parsed.metadata = metadataRest;
  return parsed;
}

function upstreamBody(parsed, model) {
  const body = { model: model, prompt: parsed.prompt };
  if (parsed.seconds !== undefined) body.seconds = parsed.seconds;
  if (parsed.resolution !== undefined) body.resolution = parsed.resolution;
  if (parsed.size !== undefined) body.size = parsed.size;
  if (parsed.quality !== undefined) body.quality = parsed.quality;
  if (parsed.ratio !== undefined) {
    if (ASPECT_RATIO_MODELS.has(model.toLowerCase())) {
      body.aspect_ratio = parsed.ratio;
    } else {
      body.ratio = parsed.ratio;
    }
  }
  if (parsed.lastFrame) {
    if (parsed.firstFrame) body.first_frame = parsed.firstFrame;
    body.last_frame = parsed.lastFrame;
  } else if (parsed.firstFrame) {
    body.image = parsed.firstFrame;
  }
  if (parsed.images.length > 0) {
    body.images = parsed.images.map(function (item) {
      return item.url;
    });
  }
  if (parsed.videos.length > 0) {
    body.videos = parsed.videos.map(function (item) {
      return item.url;
    });
  }
  if (parsed.audios.length > 0) {
    body.audios = parsed.audios.map(function (item) {
      return item.url;
    });
  }
  if (parsed.metadata !== undefined) {
    body.metadata = clone(parsed.metadata);
  }
  return body;
}

function computeUsageFacts(parsed) {
  let inputImages = 0;
  let inputVideos = 0;
  let inputAudios = 0;
  let inputVideoSeconds = 0;

  for (let i = 0; i < parsed.images.length; i += 1) {
    if (!NON_REFERENCE_ROLES.has(parsed.images[i].role)) inputImages += 1;
  }
  for (let i = 0; i < parsed.videos.length; i += 1) {
    const item = parsed.videos[i];
    if (NON_REFERENCE_ROLES.has(item.role)) continue;
    inputVideos += 1;
    if (item.duration_seconds !== undefined) inputVideoSeconds += item.duration_seconds;
  }
  for (let i = 0; i < parsed.audios.length; i += 1) {
    const role = parsed.audios[i].role;
    if (CONTROL_AUDIO_ROLES.has(role) || NON_REFERENCE_ROLES.has(role)) continue;
    inputAudios += 1;
  }

  if (inputVideoSeconds > MAX_SECONDS) inputVideoSeconds = MAX_SECONDS;

  const billingRes =
    (parsed.resolution ? billingResolution(parsed.resolution) : "") ||
    (parsed.size ? billingResolutionFromSize(parsed.size) : "") ||
    DEFAULT_BILLING_RESOLUTION;

  return {
    count: 1,
    seconds: parsed.seconds !== undefined ? parsed.seconds : DEFAULT_BILLING_SECONDS,
    resolution: billingRes,
    input_images: Math.min(inputImages, MAX_INPUT_MEDIA),
    input_videos: Math.min(inputVideos, MAX_INPUT_MEDIA),
    input_audios: Math.min(inputAudios, MAX_INPUT_MEDIA),
    input_video_seconds: inputVideoSeconds,
  };
}

function decodeFormField(values, field) {
  if (!Array.isArray(values) || values.length !== 1 || typeof values[0] !== "string") {
    fail("form field " + field + " must be a single string");
  }
  return values[0];
}

function decodedBody(body) {
  if (!isObject(body)) fail("video request body is missing");
  if (body.kind === "json") {
    if (!isObject(body.value)) fail("video request body must be a JSON object");
    return clone(body.value);
  }
  if (body.kind !== "form" && body.kind !== "multipart") {
    fail("unsupported video request body kind");
  }
  if (Array.isArray(body.files) && body.files.length > 0) {
    fail("Xiaoxiao requires public HTTP(S) media URLs; local file upload is not supported");
  }
  if (!isObject(body.fields)) fail("video request fields are missing");

  const request = {};
  const keys = Object.keys(body.fields);
  for (let i = 0; i < keys.length; i += 1) {
    const field = keys[i];
    const cleanField = field.replace(/\[\]$/, "");
    const values = body.fields[field];
    if (!Array.isArray(values) || values.length === 0) fail("form field " + field + " is missing");
    if (cleanField === "metadata") {
      const raw = decodeFormField(values, field);
      try {
        request.metadata = JSON.parse(raw);
      } catch (_err) {
        fail("metadata must be valid JSON");
      }
      continue;
    }
    if (METADATA_ARRAY_FIELDS.has(cleanField)) {
      if (values.length === 1 && trimmed(values[0]).charAt(0) === "[") {
        try {
          request[cleanField] = JSON.parse(values[0]);
        } catch (_err) {
          fail("form field " + field + " must be valid JSON");
        }
      } else {
        request[cleanField] = values;
      }
      continue;
    }
    const raw = decodeFormField(values, field);
    if (NUMERIC_FORM_FIELDS.has(cleanField)) {
      const num = Number(raw.trim());
      if (!Number.isFinite(num)) fail("form field " + field + " must be a number");
      request[cleanField] = num;
      continue;
    }
    request[cleanField] = raw;
  }
  return request;
}

function authHeaders(ctx) {
  const apiKey = trimmed(ctx && ctx.apiKey);
  if (!apiKey) fail("channel API key is required");
  return {
    Authorization: "Bearer " + apiKey,
    Accept: "application/json",
  };
}

function upstreamTaskID(value, label) {
  const id = typeof value === "string" ? value.trim() : typeof value === "number" ? String(value) : "";
  if (!/^[A-Za-z0-9_.:-]{1,200}$/.test(id)) fail(label + " task id is invalid");
  return id;
}

function unwrapBody(raw) {
  if (isObject(raw) && isObject(raw.data) && (raw.data.id !== undefined || raw.data.task_id !== undefined || raw.data.status !== undefined)) {
    return raw.data;
  }
  return raw;
}

function sanitizeReason(value, ctx) {
  let text = "";
  if (typeof value === "string") text = value.trim();
  else if (typeof value === "number") text = String(value);
  if (text) {
    const apiKey = trimmed(ctx && ctx.apiKey);
    if (apiKey) text = text.split(apiKey).join("[redacted]");
    text = text.replace(/https?:\/\/[^\s"'<>)\]}，。；！？、]+/gi, " ");
    text = text.replace(/Bearer\s+\S+/gi, "Bearer [redacted]").replace(/\bsk-[A-Za-z0-9_-]+/g, "sk-[redacted]");
    text = text.replace(/\s{2,}/g, " ").replace(/^[\s:：,;；，、\-—]+|[\s:：,;；，、\-—]+$/g, "").trim();
  }
  if (text.length > 500) text = text.slice(0, 500);
  return text || "Video generation failed";
}

function failureReason(data, ctx) {
  if (!isObject(data)) return "Video generation failed";
  const err = data.error;
  if (isObject(err)) return sanitizeReason(err.message || err.code, ctx);
  if (err !== undefined && err !== null && err !== "") return sanitizeReason(err, ctx);
  return sanitizeReason(data.fail_reason || data.message || data.reason, ctx);
}

function progressValue(value) {
  if (typeof value === "number") {
    if (!Number.isFinite(value) || value < 0 || value > 100) return "";
    return Math.round(value) + "%";
  }
  const text = trimmed(value);
  if (/^[0-9]{1,3}(?:\.[0-9]+)?%$/.test(text)) return text;
  return "";
}

function extractVideoURL(data) {
  if (!isObject(data)) return "";
  if (trimmed(data.video_url)) return trimmed(data.video_url);
  if (trimmed(data.url)) return trimmed(data.url);
  if (isObject(data.video) && trimmed(data.video.url)) return trimmed(data.video.url);
  if (isObject(data.output) && trimmed(data.output.video_url)) return trimmed(data.output.video_url);
  if (isObject(data.data) && trimmed(data.data.video_url)) return trimmed(data.data.video_url);
  return "";
}

function checkHTTP(status) {
  if (status === undefined || status === null) return;
  if (!Number.isInteger(status) || status < 200 || status >= 300) {
    fail("Xiaoxiao video API returned HTTP " + status);
  }
}

function measuredCount(value, fallback) {
  if (Number.isInteger(value) && value >= 0 && value <= MAX_INPUT_MEDIA) return value;
  return fallback !== undefined ? fallback : 0;
}

export function buildSubmitRequest(ctx) {
  const model = trimmed(ctx && ctx.upstreamModel) || trimmed(ctx && ctx.model);
  if (!model) fail("upstream model is required");
  if (!ctx || typeof ctx.publicTaskId !== "string" || !ctx.publicTaskId.trim()) {
    fail("public task id is required");
  }
  const parsed = normalizeRequest(ctx.requestBody);
  const headers = authHeaders(ctx);
  headers["Content-Type"] = "application/json";
  headers["Idempotency-Key"] = ctx.publicTaskId.trim();
  return {
    url: apiBase(ctx) + "/v1/videos",
    method: "POST",
    headers: headers,
    body: upstreamBody(parsed, model),
    noRetry: true,
  };
}

export function parseTaskResult(ctx, value, response) {
  if (isObject(response)) {
    checkHTTP(response.status !== undefined ? response.status : response.statusCode);
  }
  if (!isObject(value)) return { status: "UNKNOWN" };
  const data = unwrapBody(value);
  if (!isObject(data)) return { status: "UNKNOWN" };
  const rawStatus = trimmed(data.status).toLowerCase();
  if (rawStatus === "completed" || rawStatus === "succeeded" || rawStatus === "success") {
    const result = { status: "SUCCESS", progress: "100%", taskData: data };
    const url = extractVideoURL(data);
    if (url) result.url = url;
    return result;
  }
  if (
    rawStatus === "failed" ||
    rawStatus === "failure" ||
    rawStatus === "error" ||
    rawStatus === "cancelled" ||
    rawStatus === "canceled"
  ) {
    return { status: "FAILURE", reason: failureReason(data, ctx), taskData: data };
  }
  if (rawStatus === "queued" || rawStatus === "pending" || rawStatus === "submitted" || rawStatus === "not_start") {
    return { status: "QUEUED", taskData: data };
  }
  if (
    rawStatus === "in_progress" ||
    rawStatus === "processing" ||
    rawStatus === "running" ||
    rawStatus === "delivering"
  ) {
    const result = { status: "IN_PROGRESS", taskData: data };
    const pct = progressValue(data.progress);
    if (pct) result.progress = pct;
    return result;
  }
  if (data.error) {
    return { status: "FAILURE", reason: failureReason(data, ctx), taskData: data };
  }
  return { status: "UNKNOWN", taskData: data };
}

export function parseSubmitResponse(ctx, response) {
  if (isObject(response)) {
    checkHTTP(response.statusCode !== undefined ? response.statusCode : response.status);
  }
  const rawBody = isObject(response) && isObject(response.body) ? response.body : response;
  if (!isObject(rawBody)) fail("Xiaoxiao submit response must be a JSON object");
  const data = unwrapBody(rawBody);
  if (!isObject(data)) fail("Xiaoxiao submit response must be a JSON object");
  if (isObject(rawBody.error) && rawBody.id === undefined && rawBody.task_id === undefined && data.id === undefined && data.task_id === undefined) {
    fail(sanitizeReason(rawBody.error.message || rawBody.error.code, ctx));
  }
  if (isObject(data.error) && data.id === undefined && data.task_id === undefined) {
    fail(sanitizeReason(data.error.message || data.error.code, ctx));
  }
  const rawID = data.id !== undefined ? data.id : data.task_id;
  const parsed = normalizeRequest(ctx && ctx.requestBody ? ctx.requestBody : {});
  const usage = computeUsageFacts(parsed);
  const submitted = {
    taskId: upstreamTaskID(rawID, "Xiaoxiao submit response"),
    taskData: data,
    state: {
      xiaoxiao: {
        model: trimmed(ctx && (ctx.upstreamModel || ctx.model)),
        usage: usage,
      },
    },
  };
  if (data.status !== undefined) {
    const immediate = parseTaskResult(ctx, data);
    if (immediate.status === "SUCCESS" || immediate.status === "FAILURE") {
      submitted.immediate = immediate;
    }
  }
  return submitted;
}

export function buildQueryRequest(ctx) {
  const id = upstreamTaskID(ctx && ctx.taskId, "Xiaoxiao query");
  return {
    url: apiBase(ctx) + "/v1/videos/" + encodeURIComponent(id),
    method: "GET",
    headers: authHeaders(ctx),
  };
}

export function extractUsage(ctx) {
  if (!ctx || ctx.usagePurpose === "billing_ratios") return {};
  const parsed = normalizeRequest(ctx.requestBody || {});
  return computeUsageFacts(parsed);
}

export function extractUsageOnComplete(task, result, data) {
  if (!result || result.status !== "SUCCESS") return {};
  const saved =
    isObject(task) && isObject(task.state) && isObject(task.state.xiaoxiao) && isObject(task.state.xiaoxiao.usage)
      ? task.state.xiaoxiao.usage
      : {};
  const body = unwrapBody(data || (task && task.data) || {});
  const usage = isObject(body) && isObject(body.usage) ? body.usage : {};

  const rawSeconds = usage.seconds !== undefined ? usage.seconds : isObject(body) ? body.seconds : undefined;
  const parsedSeconds = typeof rawSeconds === "string" ? Number(rawSeconds) : rawSeconds;
  const savedSeconds =
    typeof saved.seconds === "number" && Number.isFinite(saved.seconds) && saved.seconds > 0
      ? saved.seconds
      : undefined;
  const measuredSeconds =
    typeof parsedSeconds === "number" && Number.isFinite(parsedSeconds) && parsedSeconds > 0 && parsedSeconds <= MAX_SECONDS
      ? parsedSeconds
      : undefined;
  const seconds =
    savedSeconds !== undefined
      ? (measuredSeconds !== undefined ? Math.max(measuredSeconds, savedSeconds) : savedSeconds)
      : (measuredSeconds ?? DEFAULT_BILLING_SECONDS);

  const rawInputVideoSec =
    usage.reference_video_seconds !== undefined
      ? usage.reference_video_seconds
      : usage.input_video_seconds !== undefined
        ? usage.input_video_seconds
        : usage.input_seconds;
  const parsedInputVideoSec = typeof rawInputVideoSec === "string" ? Number(rawInputVideoSec) : rawInputVideoSec;
  const inputVideoSeconds =
    typeof parsedInputVideoSec === "number" &&
    Number.isFinite(parsedInputVideoSec) &&
    parsedInputVideoSec >= 0 &&
    parsedInputVideoSec <= MAX_SECONDS
      ? parsedInputVideoSec
      : saved.input_video_seconds !== undefined
        ? saved.input_video_seconds
        : 0;

  const resolvedRes =
    billingResolution(usage.resolution) ||
    billingResolution(isObject(body) ? body.resolution : "") ||
    billingResolution(saved.resolution) ||
    DEFAULT_BILLING_RESOLUTION;

  return {
    count: 1,
    seconds: seconds,
    resolution: resolvedRes,
    input_images: measuredCount(usage.input_images, saved.input_images),
    input_videos: measuredCount(usage.input_videos, saved.input_videos),
    input_audios: measuredCount(usage.input_audios, saved.input_audios),
    input_video_seconds: inputVideoSeconds,
  };
}

export function listArtifacts(task) {
  if (!task || task.status !== "SUCCESS") return [];
  return [{ key: "video", type: "video", mimeType: "video/mp4" }];
}

export function buildContentRequest(ctx) {
  if (!ctx || ctx.artifactKey !== "video") fail("artifact_not_found");
  const rawMethod =
    ctx.clientRequest && typeof ctx.clientRequest.method === "string" && ctx.clientRequest.method.trim()
      ? ctx.clientRequest.method.trim().toUpperCase()
      : "GET";
  const method = rawMethod === "HEAD" ? "HEAD" : "GET";
  const base = apiBase(ctx);
  const directUrl = extractVideoURL(ctx.data);

  if (directUrl) {
    if (directUrl.charAt(0) === "/") {
      const headers = authHeaders(ctx);
      headers.Accept = "video/*";
      return {
        url: base + directUrl,
        method: method,
        headers: headers,
      };
    }
    if (/^https?:\/\//i.test(directUrl)) {
      if (directUrl.toLowerCase().indexOf((base + "/v1/videos/").toLowerCase()) === 0) {
        const headers = authHeaders(ctx);
        headers.Accept = "video/*";
        return {
          url: directUrl,
          method: method,
          headers: headers,
        };
      }
      // 外部 CDN / R2 / OSS 签名直链不携带渠道密钥，且统一使用 GET 避免签名拒绝 HEAD。
      return {
        url: directUrl,
        method: "GET",
        credentialless: true,
      };
    }
  }

  const rawID =
    ctx.upstreamTaskId !== undefined && ctx.upstreamTaskId !== null
      ? ctx.upstreamTaskId
      : isObject(ctx.data)
        ? ctx.data.id || ctx.data.task_id
        : undefined;
  const id = upstreamTaskID(rawID, "Xiaoxiao content");
  const headers = authHeaders(ctx);
  headers.Accept = "video/*";
  return {
    url: base + "/v1/videos/" + encodeURIComponent(id) + "/content",
    method: method,
    headers: headers,
  };
}

export const protocols = {
  openai_video: {
    decodeRequest: function (ctx) {
      if (ctx && ctx.stream) fail("Only asynchronous video creation is supported");
      const raw = decodedBody(ctx && ctx.body);
      const parsed = normalizeRequest(raw);
      const action =
        parsed.videos.length > 0 || parsed.audios.length > 0 || parsed.images.length > 1
          ? "reference_to_video"
          : parsed.firstFrame || parsed.lastFrame || parsed.images.length > 0
            ? "image_to_video"
            : "text_to_video";
      const alias = trimmed(ctx && ctx.model) || trimmed(ctx && ctx.upstreamModel) || trimmed(raw.model);
      const requestBody = Object.assign({ model: alias }, parsed);
      return {
        kind: "submit",
        model: alias,
        action: action,
        requestBody: requestBody,
      };
    },
    render: function (ctx, task) {
      const statuses = {
        NOT_START: "queued",
        SUBMITTED: "queued",
        QUEUED: "queued",
        IN_PROGRESS: "in_progress",
        SUCCESS: "completed",
        FAILURE: "failed",
      };
      const data = unwrapBody(isObject(task && task.data) ? task.data : {});
      const output = {
        id: task && task.task_id,
        object: "video",
        model: (ctx && ctx.model) || (task && task.properties && task.properties.origin_model_name) || meta.key,
        status: (task && statuses[task.status]) || "queued",
      };
      const fields = ["progress", "seconds", "resolution", "aspect_ratio", "size", "usage"];
      for (let i = 0; i < fields.length; i += 1) {
        const key = fields[i];
        if (isObject(data) && data[key] !== undefined) output[key] = data[key];
      }
      if (task && task.status === "SUCCESS") {
        const origin =
          ctx && typeof ctx.serverAddress === "string" && /^https?:\/\//i.test(ctx.serverAddress.trim())
            ? ctx.serverAddress.trim().replace(/\/+$/, "")
            : "";
        const contentUrl = origin + "/v1/videos/" + encodeURIComponent(task.task_id) + "/content";
        output.url = contentUrl;
        output.video_url = contentUrl;
      }
      if (task && task.status === "FAILURE") {
        output.error = {
          code: "video_generation_failed",
          message: sanitizeReason((task && task.fail_reason) || failureReason(data, {}), {}),
        };
      }
      return output;
    },
  },
};
