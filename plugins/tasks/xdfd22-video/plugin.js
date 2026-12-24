/**
 * XDFD22（xdfd22.top）统一视频异步任务协议插件（宿主 openai_video 协议）。
 *
 * 接口约定（依据 https://xdfd22.top/studio/docs/index.html ）：
 *   提交视频：POST /v1/videos
 *   查询任务：GET  /v1/tasks/{id}
 *   获取制品：GET  /v1/tasks/{id}/artifacts
 *   下载视频：GET  制品返回的签名 content_url（不附加 Authorization 令牌）
 *
 * 兼容标准 OpenAI 视频请求与 Canvas 下发的 metadata.content / metadata.resolution /
 * metadata.ratio 参数结构，按 XDFD22 各型号字段合同自动翻译提交；参考素材与首尾帧仅接收
 * 公网可直接 GET 读取的 HTTPS 文件直链，不接收本地文件、二进制上传或 Base64 data URL。
 *
 * 模型通过 channel + GET /v1/models 动态发现；用量上报 count、seconds、resolution
 * 及参考素材数，管理员可在 New API 计费配置中按秒或按条阶梯定价。
 */

const DEFAULT_BASE_URL = "https://xdfd22.top";
const MIN_SECONDS = 1;
const MAX_SECONDS = 3600;
const MAX_INPUT_MEDIA = 128;

/** 各已发布型号的字段映射与默认用量档位（来源：contracts.catalog-20261128-p-sd25.json）。 */
const KNOWN_MODELS = {
  "LG-sd2.0-933": { secondsField: "seconds", ratioField: "aspect_ratio", supportsMediaArrays: true, supportsFrames: false, defaultSeconds: 5, defaultResolution: "720p", defaultRatio: "16:9", resolutions: ["480p", "720p", "1080p", "4k"] },
  "LG-sd2.0-fast-933": { secondsField: "seconds", ratioField: "aspect_ratio", supportsMediaArrays: true, supportsFrames: false, defaultSeconds: 5, defaultResolution: "720p", defaultRatio: "16:9", resolutions: ["720p"] },
  "LG-sd2.5-LL-EC": { secondsField: "seconds", ratioField: "aspect_ratio", supportsMediaArrays: true, supportsFrames: false, defaultSeconds: 5, defaultResolution: "720p", defaultRatio: "16:9", resolutions: ["480p", "720p", "1080p"] },
  "LG-sd2.0-fast-EC": { secondsField: "seconds", ratioField: "ratio", supportsMediaArrays: true, supportsVideoAudio: false, supportsFrames: false, defaultSeconds: 5, defaultResolution: "720p", defaultRatio: "16:9", resolutions: ["720p"] },
  "P-sd25-720p-30s": { secondsField: "seconds", ratioField: "aspect_ratio", supportsMediaArrays: true, supportsFrames: false, defaultSeconds: 5, defaultResolution: "720p", defaultRatio: "16:9", resolutions: ["720p"] },
  "SD2.5-yz": { secondsField: "seconds", ratioField: "aspect_ratio", supportsMediaArrays: true, supportsFrames: false, defaultSeconds: 5, defaultResolution: "720p", defaultRatio: "16:9", resolutions: ["480p", "720p"] },
  "LL- 2.5 满参（满血）": { secondsField: "seconds", ratioField: "aspect_ratio", supportsMediaArrays: true, supportsFrames: false, defaultSeconds: 5, defaultResolution: "720p", defaultRatio: "16:9", resolutions: ["720p", "1080p", "2k", "4k"] },
  "L-Sd2.0-fast-933-支持人脸": { secondsField: "seconds", ratioField: "ratio", supportsMediaArrays: true, supportsFrames: false, defaultSeconds: 5, defaultResolution: "720p", defaultRatio: "16:9", resolutions: ["480p", "720p"] },
  "L-Sd2.0-满血-933-支持人脸": { secondsField: "seconds", ratioField: "ratio", supportsMediaArrays: true, supportsFrames: false, defaultSeconds: 5, defaultResolution: "720p", defaultRatio: "16:9", resolutions: ["480p", "720p"] },
  "L-Sd2.0-mini-933-支持人脸": { secondsField: "seconds", ratioField: "ratio", supportsMediaArrays: true, supportsFrames: false, defaultSeconds: 5, defaultResolution: "720p", defaultRatio: "16:9", resolutions: ["480p", "720p"] },
  "L-Sd2.5--flash-10-5-5-支持人脸": { secondsField: "seconds", ratioField: "ratio", supportsMediaArrays: true, supportsFrames: false, defaultSeconds: 5, defaultResolution: "720p", defaultRatio: "16:9", resolutions: ["480p", "720p"] },
  "L-Sd2.5-30-10-10-支持人脸": { secondsField: "seconds", ratioField: "ratio", supportsMediaArrays: true, supportsFrames: false, defaultSeconds: 5, defaultResolution: "720p", defaultRatio: "16:9", resolutions: ["480p", "720p", "1080p"] },
  "全能2.0-fast-480p": { secondsField: "seconds", ratioField: "ratio", supportsMediaArrays: true, supportsFrames: false, defaultSeconds: 5, defaultResolution: "480p", defaultRatio: "16:9", resolutions: ["480p"] },
  "全能2.0-fast-720p": { secondsField: "seconds", ratioField: "ratio", supportsMediaArrays: true, supportsFrames: false, defaultSeconds: 5, defaultResolution: "720p", defaultRatio: "16:9", resolutions: ["720p"] },
  "全能2.0-mini-480p": { secondsField: "seconds", ratioField: "ratio", supportsMediaArrays: true, supportsFrames: false, defaultSeconds: 5, defaultResolution: "480p", defaultRatio: "16:9", resolutions: ["480p"] },
  "全能2.0-mini-720p": { secondsField: "seconds", ratioField: "ratio", supportsMediaArrays: true, supportsFrames: false, defaultSeconds: 5, defaultResolution: "720p", defaultRatio: "16:9", resolutions: ["720p"] },
  "H-特M-Sd2.0-mini-按条": { secondsField: "seconds", ratioField: "ratio", supportsMediaArrays: true, supportsFrames: false, defaultSeconds: 5, defaultResolution: "720p", defaultRatio: "16:9", resolutions: ["720p"] },
  "H-特M-Sd2.0-fast-按条": { secondsField: "seconds", ratioField: "ratio", supportsMediaArrays: true, supportsFrames: false, defaultSeconds: 5, defaultResolution: "720p", defaultRatio: "16:9", resolutions: ["480p", "720p"] },
  "H-特M-Sd2.0-满血-按条": { secondsField: "seconds", ratioField: "ratio", supportsMediaArrays: true, supportsFrames: false, defaultSeconds: 5, defaultResolution: "720p", defaultRatio: "16:9", resolutions: ["480p", "720p", "1080p", "4k"] },
  "H-特M-Sd2.5-全参-按秒": { secondsField: "seconds", ratioField: "ratio", supportsMediaArrays: true, supportsFrames: false, defaultSeconds: 5, defaultResolution: "720p", defaultRatio: "16:9", resolutions: ["480p", "720p", "1080p"] },
  "H-特M-Sd2.5-全参-按条": { secondsField: "seconds", ratioField: "ratio", supportsMediaArrays: true, supportsFrames: false, defaultSeconds: 5, defaultResolution: "720p", defaultRatio: "16:9", resolutions: ["480p", "720p"] },
  "X-sd2.5-无限并发版-满血满参": { secondsField: "seconds", ratioField: "ratio", supportsMediaArrays: true, supportsFrames: false, defaultSeconds: 5, defaultResolution: "720p", defaultRatio: "16:9", resolutions: ["480p", "720p"] },
  "X-magi-2": { secondsField: "duration", ratioField: "ratio", supportsMediaArrays: true, supportsFrames: true, defaultSeconds: 5, defaultResolution: "1080p", defaultRatio: "16:9", resolutions: ["480p", "720p", "1080p"] },
};

const KNOWN_MODEL_CASES = new Map(
  Object.keys(KNOWN_MODELS).map(function (name) {
    return [name.toLowerCase(), name];
  }),
);

const DEFAULT_CONTRACT = {
  secondsField: "seconds",
  ratioField: "ratio",
  supportsMediaArrays: true,
  supportsVideoAudio: true,
  supportsFrames: false,
  defaultSeconds: 5,
  defaultResolution: "720p",
  defaultRatio: "16:9",
  resolutions: ["480p", "720p", "1080p", "4k"],
};

const ALLOWED_RATIOS = new Set(["21:9", "16:9", "4:3", "1:1", "3:4", "9:16"]);
const RESOLUTIONS = ["360p", "480p", "720p", "768p", "1080p", "2k", "4k"];
const BILLING_RESOLUTIONS = ["360P", "480P", "720P", "768P", "1080P", "2K", "4K"];

function billingResolution(value) {
  const key = typeof value === "string" ? value.trim().toLowerCase() : "";
  switch (key) {
    case "360p":
      return "360P";
    case "480p":
      return "480P";
    case "720p":
      return "720P";
    case "768p":
      return "768P";
    case "1080p":
    case "1088p":
      return "1080P";
    case "2k":
    case "1440p":
      return "2K";
    case "4k":
    case "2160p":
      return "4K";
    default:
      return "720P";
  }
}

export const meta = {
  apiVersion: 1,
  key: "xdfd22-video",
  name: "XDFD22 视频",
  description: {
    en: "XDFD22 unified video generation plugin",
    zh: "XDFD22（xdfd22.top）全系视频模型插件",
  },
  version: "1.2.0",
  author: { name: "custom" },
  website: "https://xdfd22.top/studio/docs/index.html",
  baseUrl: DEFAULT_BASE_URL,
  allowedHosts: ["xdfd22.top:443", "video.xdfd22.top:443"],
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
  usageExamples: [
    { label: "360P · 5s", facts: { count: 1, seconds: 5, resolution: "360P", input_images: 0, input_videos: 0, input_audios: 0, input_video_seconds: 0 } },
    { label: "480P · 5s", facts: { count: 1, seconds: 5, resolution: "480P", input_images: 0, input_videos: 0, input_audios: 0, input_video_seconds: 0 } },
    { label: "720P · 5s", facts: { count: 1, seconds: 5, resolution: "720P", input_images: 0, input_videos: 0, input_audios: 0, input_video_seconds: 0 } },
    { label: "768P · 5s", facts: { count: 1, seconds: 5, resolution: "768P", input_images: 0, input_videos: 0, input_audios: 0, input_video_seconds: 0 } },
    { label: "1080P · 5s", facts: { count: 1, seconds: 5, resolution: "1080P", input_images: 0, input_videos: 0, input_audios: 0, input_video_seconds: 0 } },
    { label: "2K · 5s", facts: { count: 1, seconds: 5, resolution: "2K", input_images: 0, input_videos: 0, input_audios: 0, input_video_seconds: 0 } },
    { label: "4K · 5s", facts: { count: 1, seconds: 5, resolution: "4K", input_images: 0, input_videos: 0, input_audios: 0, input_video_seconds: 0 } },
  ],
};

const FIRST_FRAME_FIELDS = ["first_frame", "first_frame_url", "firstFrame", "start_frame", "image", "input_reference"];
const LAST_FRAME_FIELDS = ["last_frame", "last_frame_url", "lastFrame", "end_frame"];
const IMAGE_LIST_FIELDS = ["images", "image_urls", "reference_images", "referenceImages"];
const VIDEO_LIST_FIELDS = ["videos", "video_urls", "reference_videos", "referenceVideos"];
const AUDIO_LIST_FIELDS = ["audios", "audio_urls", "reference_audios", "referenceAudios"];
const SECONDS_FIELDS = ["seconds", "duration", "duration_seconds", "durationSeconds", "video_duration"];
const RATIO_FIELDS = ["ratio", "aspect_ratio"];
const RESOLUTION_FIELDS = ["resolution", "video_resolution", "videoResolution"];

const REQUEST_FIELDS = new Set([
  "model",
  "prompt",
  "seconds",
  "duration",
  "duration_seconds",
  "durationSeconds",
  "video_duration",
  "ratio",
  "aspect_ratio",
  "resolution",
  "video_resolution",
  "videoResolution",
  "size",
  "n",
  "image",
  "input_reference",
  "first_frame",
  "first_frame_url",
  "firstFrame",
  "start_frame",
  "last_frame",
  "last_frame_url",
  "lastFrame",
  "end_frame",
  "images",
  "image_urls",
  "reference_images",
  "referenceImages",
  "videos",
  "video_urls",
  "reference_videos",
  "referenceVideos",
  "audios",
  "audio_urls",
  "reference_audios",
  "referenceAudios",
  "references",
  "metadata",
]);

const METADATA_MEDIA_FIELDS = new Set(
  IMAGE_LIST_FIELDS.concat(VIDEO_LIST_FIELDS, AUDIO_LIST_FIELDS, ["metadata"]),
);
const NUMERIC_FORM_FIELDS = new Set(SECONDS_FIELDS.concat(["n"]));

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

function modelSpec(model) {
  const exact = trimmed(model);
  if (exact && Object.prototype.hasOwnProperty.call(KNOWN_MODELS, exact)) {
    return Object.assign({ canonicalModel: exact }, DEFAULT_CONTRACT, KNOWN_MODELS[exact]);
  }
  const lower = exact.toLowerCase();
  if (lower && KNOWN_MODEL_CASES.has(lower)) {
    const key = KNOWN_MODEL_CASES.get(lower);
    return Object.assign({ canonicalModel: key }, DEFAULT_CONTRACT, KNOWN_MODELS[key]);
  }
  return Object.assign({ canonicalModel: exact }, DEFAULT_CONTRACT);
}

function mediaURL(value, field) {
  const url = trimmed(value);
  if (!url) fail(field + " must be a public HTTPS URL");
  if (/^data:/i.test(url)) {
    fail("XDFD22 does not accept Base64 data URLs in " + field + "; please provide a public HTTPS URL");
  }
  if (!/^https:\/\/[^/?#@\s]+(?:[/?#][^\s]*)?$/i.test(url)) {
    fail(field + " must be a public HTTPS URL");
  }
  const authority = url.replace(/^https:\/\//i, "").split(/[/?#]/)[0];
  const host = authority.toLowerCase().split(":")[0];
  if (
    host === "localhost" ||
    host === "0.0.0.0" ||
    host.indexOf(".") < 0 ||
    host.endsWith(".localhost") ||
    host.endsWith(".local") ||
    host.startsWith("127.") ||
    host.startsWith("10.") ||
    host.startsWith("192.168.") ||
    host.startsWith("169.254.") ||
    /^172\.(1[6-9]|2[0-9]|3[0-1])\./.test(host)
  ) {
    fail(field + " must be a public HTTPS URL");
  }
  return url;
}

function conflictURL(current, next, label) {
  if (current && current !== next) fail(label + " conflicts with another reference");
  return next;
}

function mediaItems(value, field) {
  if (value === undefined || value === null) return [];
  let list = value;
  if (typeof value === "string") {
    const text = value.trim();
    if (!text) return [];
    if (text.charAt(0) === "[") {
      try {
        list = JSON.parse(text);
      } catch (_err) {
        fail(field + " must be a JSON array of HTTPS URLs");
      }
    } else {
      list = [text];
    }
  }
  if (!Array.isArray(list)) fail(field + " must be an array of HTTPS URLs");
  return list;
}

function mediaItem(value, field) {
  if (typeof value === "string") return { url: mediaURL(value, field) };
  if (!isObject(value)) fail(field + " must contain HTTPS URL strings or objects");
  const keys = Object.keys(value);
  for (let i = 0; i < keys.length; i += 1) {
    if (keys[i] !== "url" && keys[i] !== "duration_seconds" && keys[i] !== "durationSeconds") {
      fail("unsupported " + field + " item field: " + keys[i]);
    }
  }
  const item = { url: mediaURL(value.url, field) };
  const rawDur = value.duration_seconds !== undefined ? value.duration_seconds : value.durationSeconds;
  if (rawDur !== undefined && rawDur !== null) {
    item.duration = parseSeconds(rawDur, field + ".duration_seconds");
  }
  return item;
}

function collectMedia(source, field, aliases) {
  let items;
  for (let i = 0; i < aliases.length; i += 1) {
    const alias = aliases[i];
    if (source[alias] === undefined || source[alias] === null) continue;
    const list = mediaItems(source[alias], alias);
    const normalized = [];
    for (let j = 0; j < list.length; j += 1) {
      normalized.push(mediaItem(list[j], alias));
    }
    if (items !== undefined) {
      if (JSON.stringify(items) !== JSON.stringify(normalized)) fail(alias + " conflicts with " + field);
      continue;
    }
    items = normalized;
  }
  return items || [];
}

function frameURL(value, field) {
  if (Array.isArray(value)) {
    if (value.length !== 1) fail(field + " must contain a single HTTPS image URL");
    return frameURL(value[0], field);
  }
  if (typeof value === "string") return mediaURL(value, field);
  if (!isObject(value)) fail(field + " must be an HTTPS image URL");
  const keys = Object.keys(value);
  for (let i = 0; i < keys.length; i += 1) {
    if (keys[i] !== "url" && keys[i] !== "image_url") fail("unsupported " + field + " field: " + keys[i]);
  }
  if (value.url !== undefined) return mediaURL(value.url, field);
  if (value.image_url !== undefined) {
    if (typeof value.image_url === "string") return mediaURL(value.image_url, field);
    if (isObject(value.image_url) && value.image_url.url !== undefined) return mediaURL(value.image_url.url, field);
  }
  fail(field + " must be an HTTPS image URL");
}

function parseSeconds(value, field) {
  const seconds = typeof value === "string" && value.trim() !== "" ? Number(value.trim()) : value;
  if (typeof seconds !== "number" || !Number.isInteger(seconds) || seconds < MIN_SECONDS || seconds > MAX_SECONDS) {
    fail(field + " must be an integer between " + MIN_SECONDS + " and " + MAX_SECONDS);
  }
  return seconds;
}

function parseRatio(value, field) {
  const text = trimmed(value);
  if (!text) fail(field + " must not be empty");
  if (text.toLowerCase() === "adaptive") return "adaptive";
  if (!ALLOWED_RATIOS.has(text)) {
    fail(field + " must be one of 21:9, 16:9, 4:3, 1:1, 3:4, 9:16");
  }
  return text;
}

function parseResolution(value, field) {
  const raw = trimmed(value).toLowerCase();
  if (!raw) fail(field + " must not be empty");
  if (raw === "1080" || raw === "fhd") return "1080p";
  if (raw === "768") return "768p";
  if (raw === "720" || raw === "hd") return "720p";
  if (raw === "480" || raw === "sd") return "480p";
  if (raw === "360") return "360p";
  if (raw === "1440" || raw === "1440p" || raw === "2k") return "2k";
  if (raw === "2160p" || raw === "uhd" || raw === "4k") return "4k";
  if (!/^\S{1,32}$/.test(raw)) fail(field + " must be a resolution tier like 720p");
  return raw;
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

function greatestCommonDivisor(left, right) {
  while (right) {
    const r = left % right;
    left = right;
    right = r;
  }
  return left;
}

function parseSize(value) {
  const m = /^([0-9]{2,5})x([0-9]{2,5})$/i.exec(trimmed(value));
  if (!m) fail("size must be a pixel size like 1280x720");
  return { width: Number(m[1]), height: Number(m[2]) };
}

function sizeRatio(size) {
  const d = greatestCommonDivisor(size.width, size.height);
  return size.width / d + ":" + size.height / d;
}

function sizeResolution(size) {
  const shortEdge = Math.min(size.width, size.height);
  if (shortEdge >= 2000) return "4k";
  if (shortEdge >= 1350) return "2k";
  if (shortEdge >= 1000) return "1080p";
  if (shortEdge >= 750) return "768p";
  if (shortEdge >= 640) return "720p";
  if (shortEdge >= 400) return "480p";
  if (shortEdge >= 320) return "360p";
  return "";
}

function resolutionFact(value, spec) {
  const text = trimmed(value).toLowerCase();
  if (!text) return "";
  if (spec.resolutions.indexOf(text) >= 0) return text;
  if (RESOLUTIONS.indexOf(text) >= 0) return text;
  return "";
}

function mergeMetadataScalar(source, metadata, field) {
  if (metadata[field] === undefined || metadata[field] === null) return;
  if (field === "ratio" && trimmed(metadata[field]).toLowerCase() === "adaptive" && source.ratio !== undefined) return;
  if (source[field] !== undefined && JSON.stringify(source[field]) !== JSON.stringify(metadata[field])) {
    fail("metadata." + field + " conflicts with " + field);
  }
  source[field] = metadata[field];
}

function extractMediaURLFromContentItem(item, typeKey, fieldLabel) {
  const rawVal = item[typeKey];
  if (typeof rawVal === "string") return mediaURL(rawVal, fieldLabel);
  if (isObject(rawVal)) {
    const keys = Object.keys(rawVal);
    for (let i = 0; i < keys.length; i += 1) {
      if (keys[i] !== "url") fail("unsupported " + fieldLabel + " field: " + keys[i]);
    }
    return mediaURL(rawVal.url, fieldLabel);
  }
  fail(fieldLabel + " must contain an HTTPS url");
}

function collectContent(metadata, prompt, target) {
  const content = metadata.content;
  if (content === undefined) return;
  if (!Array.isArray(content)) fail("metadata.content must be an array");
  for (let i = 0; i < content.length; i += 1) {
    const item = content[i];
    if (!isObject(item)) fail("metadata.content must contain objects");
    const type = item.type;
    if (type === "text") {
      const keys = Object.keys(item);
      for (let k = 0; k < keys.length; k += 1) {
        if (keys[k] !== "type" && keys[k] !== "text" && keys[k] !== "role") {
          fail("unsupported metadata.content text field: " + keys[k]);
        }
      }
      if (typeof item.text !== "string" || item.text.trim() !== prompt) {
        fail("metadata.content text must match prompt");
      }
      continue;
    }
    if (type !== "image_url" && type !== "video_url" && type !== "audio_url") {
      fail("unsupported metadata.content item type: " + String(type));
    }
    const keys = Object.keys(item);
    for (let k = 0; k < keys.length; k += 1) {
      const key = keys[k];
      if (key !== "type" && key !== "role" && key !== type && key !== "durationSeconds" && key !== "duration_seconds") {
        fail("unsupported metadata.content item field: " + key);
      }
    }
    const url = extractMediaURLFromContentItem(item, type, "metadata.content." + type);
    const role = item.role === undefined || item.role === null ? "" : trimmed(item.role);
    if (type === "image_url") {
      if (role === "first_frame") {
        target.firstFrame = conflictURL(target.firstFrame, url, "first frame");
      } else if (role === "last_frame") {
        target.lastFrame = conflictURL(target.lastFrame, url, "last frame");
      } else if (!role || role === "reference_image") {
        target.images.push({ url: url });
      } else {
        fail("unsupported metadata.content image role: " + role);
      }
    } else if (type === "video_url") {
      if (role && role !== "reference_video") fail("unsupported metadata.content video role: " + role);
      const videoItem = { url: url };
      const rawDur = item.duration_seconds !== undefined ? item.duration_seconds : item.durationSeconds;
      if (rawDur !== undefined && rawDur !== null) {
        videoItem.duration = parseSeconds(rawDur, "metadata.content.durationSeconds");
      }
      target.videos.push(videoItem);
    } else if (type === "audio_url") {
      if (role && role !== "reference_audio") fail("unsupported metadata.content audio role: " + role);
      target.audios.push({ url: url });
    }
  }
}

function normalizeRequest(rawBody, model) {
  if (!isObject(rawBody)) fail("video request body must be a JSON object");
  const topKeys = Object.keys(rawBody);
  for (let i = 0; i < topKeys.length; i += 1) {
    if (!REQUEST_FIELDS.has(topKeys[i])) fail("unsupported video request field: " + topKeys[i]);
  }
  const prompt = trimmed(rawBody.prompt);
  if (!prompt) fail("prompt is required");

  const spec = modelSpec(model);
  const source = clone(rawBody);
  const target = { images: [], videos: [], audios: [], firstFrame: "", lastFrame: "" };

  if (source.metadata !== undefined && source.metadata !== null) {
    if (!isObject(source.metadata)) fail("metadata must be an object");
    const metaKeys = Object.keys(source.metadata);
    for (let i = 0; i < metaKeys.length; i += 1) {
      const mk = metaKeys[i];
      if (!REQUEST_FIELDS.has(mk) && mk !== "content" && mk !== "omni_reference_task_type") {
        fail("unsupported metadata field: " + mk);
      }
    }
    if (
      source.metadata.omni_reference_task_type !== undefined &&
      source.metadata.omni_reference_task_type !== null &&
      source.metadata.omni_reference_task_type !== "reference"
    ) {
      fail("metadata.omni_reference_task_type=" + String(source.metadata.omni_reference_task_type) + " is not supported by XDFD22");
    }
    collectContent(source.metadata, prompt, target);
    const scalars = SECONDS_FIELDS.concat(RATIO_FIELDS, RESOLUTION_FIELDS, FIRST_FRAME_FIELDS, LAST_FRAME_FIELDS, IMAGE_LIST_FIELDS, VIDEO_LIST_FIELDS, AUDIO_LIST_FIELDS);
    for (let i = 0; i < scalars.length; i += 1) {
      mergeMetadataScalar(source, source.metadata, scalars[i]);
    }
  }

  let firstFrame = target.firstFrame;
  for (let i = 0; i < FIRST_FRAME_FIELDS.length; i += 1) {
    const field = FIRST_FRAME_FIELDS[i];
    if (source[field] === undefined || source[field] === null) continue;
    firstFrame = conflictURL(firstFrame, frameURL(source[field], field), "first frame");
  }
  let lastFrame = target.lastFrame;
  for (let i = 0; i < LAST_FRAME_FIELDS.length; i += 1) {
    const field = LAST_FRAME_FIELDS[i];
    if (source[field] === undefined || source[field] === null) continue;
    lastFrame = conflictURL(lastFrame, frameURL(source[field], field), "last frame");
  }

  const extraImages = collectMedia(source, "images", IMAGE_LIST_FIELDS);
  const extraVideos = collectMedia(source, "videos", VIDEO_LIST_FIELDS);
  const extraAudios = collectMedia(source, "audios", AUDIO_LIST_FIELDS);

  let mixedReferences;
  if (source.references !== undefined && source.references !== null) {
    if (!Array.isArray(source.references)) fail("references must be an array");
    if (
      target.images.length > 0 || target.videos.length > 0 || target.audios.length > 0 ||
      extraImages.length > 0 || extraVideos.length > 0 || extraAudios.length > 0
    ) {
      fail("references cannot be combined with images, videos, audios, or metadata.content media");
    }
    mixedReferences = [];
    for (let i = 0; i < source.references.length; i += 1) {
      const item = source.references[i];
      if (!isObject(item)) fail("references items must be objects");
      const refType = trimmed(item.type).toLowerCase();
      if (refType !== "image" && refType !== "video" && refType !== "audio") {
        fail("unsupported references item type: " + String(item.type));
      }
      const refURL = mediaURL(item.source !== undefined ? item.source : item.url, "references");
      if (refType === "image") target.images.push({ url: refURL });
      else if (refType === "video") {
        const videoRef = { url: refURL };
        const rawDur = item.duration_seconds !== undefined ? item.duration_seconds : item.durationSeconds;
        if (rawDur !== undefined && rawDur !== null) videoRef.duration = parseSeconds(rawDur, "references.durationSeconds");
        target.videos.push(videoRef);
      } else target.audios.push({ url: refURL });
      mixedReferences.push({ type: refType, source: refURL });
    }
  }

  const images = target.images.map(function (item) { return item.url; }).concat(extraImages.map(function (item) { return item.url; }));
  const allVideos = target.videos.concat(extraVideos);
  const videos = allVideos.map(function (item) {
    return item.duration ? { url: item.url, duration_seconds: item.duration } : item.url;
  });
  const audios = target.audios.map(function (item) { return item.url; }).concat(extraAudios.map(function (item) { return item.url; }));

  let inputVideoSeconds = 0;
  for (let i = 0; i < allVideos.length; i += 1) {
    if (allVideos[i].duration) inputVideoSeconds += allVideos[i].duration;
  }

  if (spec.supportsVideoAudio === false && (videos.length > 0 || audios.length > 0)) {
    fail(spec.canonicalModel + " only supports image references; reference videos/audios are not supported");
  }

  if (spec.supportsFrames) {
    if (lastFrame && !firstFrame) {
      fail("last_frame requires first_frame on " + spec.canonicalModel);
    }
    if ((firstFrame || lastFrame) && (images.length > 0 || videos.length > 0 || audios.length > 0)) {
      fail("first_frame/last_frame cannot be combined with mixed reference arrays on " + spec.canonicalModel);
    }
  } else {
    if (lastFrame) {
      fail("last_frame is not supported by " + spec.canonicalModel);
    }
    if (firstFrame) {
      images.unshift(firstFrame);
      firstFrame = "";
    }
  }

  const seconds = collectScalar(source, "seconds", SECONDS_FIELDS, parseSeconds);
  let ratio = collectScalar(source, "ratio", RATIO_FIELDS, parseRatio);
  let resolution = collectScalar(source, "resolution", RESOLUTION_FIELDS, parseResolution);

  if (source.size !== undefined && source.size !== null) {
    if (typeof source.size !== "string") fail("size must be a pixel size like 1280x720");
    const size = parseSize(source.size);
    const derivedRatio = sizeRatio(size);
    if (!ALLOWED_RATIOS.has(derivedRatio)) {
      fail("size aspect ratio " + derivedRatio + " is not supported by XDFD22");
    }
    if (ratio !== undefined && ratio !== "adaptive" && ratio !== derivedRatio) {
      fail("ratio conflicts with size");
    }
    ratio = derivedRatio;
    const derivedRes = sizeResolution(size);
    if (derivedRes) {
      const fact = resolutionFact(resolution, spec);
      if (fact && fact !== derivedRes) fail("resolution conflicts with size");
      if (resolution === undefined) resolution = derivedRes;
    }
  }

  if (ratio === "adaptive") {
    ratio = spec.defaultRatio || "16:9";
  }

  if (source.n !== undefined && source.n !== null && Number(source.n) !== 1) {
    fail("Only n=1 is supported");
  }

  const normalized = {
    prompt: prompt,
    images: images,
    videos: videos,
    audios: audios,
  };
  if (firstFrame) normalized.first_frame = firstFrame;
  if (lastFrame) normalized.last_frame = lastFrame;
  if (mixedReferences && mixedReferences.length > 0) normalized.references = mixedReferences;
  if (seconds !== undefined) normalized.seconds = seconds;
  if (resolution !== undefined) normalized.resolution = resolution;
  if (ratio !== undefined) normalized.ratio = ratio;

  const usage = {
    count: 1,
    seconds: seconds !== undefined ? seconds : spec.defaultSeconds,
    resolution: billingResolution(resolutionFact(resolution, spec) || spec.defaultResolution),
    input_images: Math.min(images.length, MAX_INPUT_MEDIA),
    input_videos: Math.min(videos.length, MAX_INPUT_MEDIA),
    input_audios: Math.min(audios.length, MAX_INPUT_MEDIA),
    input_video_seconds: inputVideoSeconds,
  };

  return { body: normalized, usage: usage, spec: spec };
}

function upstreamBody(normalized, model, spec) {
  const body = { model: model, prompt: normalized.prompt };
  if (normalized.seconds !== undefined) {
    body[spec.secondsField || "seconds"] = normalized.seconds;
  }
  if (normalized.resolution !== undefined) {
    body.resolution = normalized.resolution;
  }
  if (normalized.ratio !== undefined) {
    body[spec.ratioField || "ratio"] = normalized.ratio;
  }
  if (normalized.first_frame) body.first_frame = normalized.first_frame;
  if (normalized.last_frame) body.last_frame = normalized.last_frame;
  if (normalized.references && normalized.references.length > 0) {
    body.references = normalized.references.slice();
    return body;
  }
  if (normalized.images.length > 0) body.images = normalized.images.slice();
  if (normalized.videos.length > 0) {
    body.videos = normalized.videos.map(function (item) {
      return typeof item === "string" ? item : item.url;
    });
  }
  if (normalized.audios.length > 0) body.audios = normalized.audios.slice();
  return body;
}

function decodeFormField(value, field) {
  if (Array.isArray(value)) {
    if (value.length !== 1) fail("form field " + field + " must be submitted once");
    value = value[0];
  }
  if (typeof value !== "string") fail("form field " + field + " must be a string");
  return value;
}

function decodedBody(body) {
  if (!isObject(body)) fail("video request body is missing");
  if (body.kind === "json") {
    if (!isObject(body.value)) fail("video request body must be a JSON object");
    return clone(body.value);
  }
  if (body.kind !== "form" && body.kind !== "multipart") fail("unsupported video request body kind");
  if (Array.isArray(body.files) && body.files.length > 0) {
    fail("XDFD22 requires directly readable public HTTPS URLs; local file upload is not supported");
  }
  if (!isObject(body.fields)) fail("video request fields are missing");
  const request = {};
  const keys = Object.keys(body.fields);
  for (let i = 0; i < keys.length; i += 1) {
    const field = keys[i];
    const values = body.fields[field];
    if (!Array.isArray(values) || values.length === 0) fail("form field " + field + " is missing");
    if (METADATA_MEDIA_FIELDS.has(field)) {
      if (values.length === 1 && trimmed(values[0]).charAt(0) === "[") {
        try {
          request[field] = JSON.parse(values[0]);
        } catch (_err) {
          fail("form field " + field + " must be valid JSON");
        }
      } else if (values.length === 1 && field === "metadata" && trimmed(values[0]).charAt(0) === "{") {
        try {
          request[field] = JSON.parse(values[0]);
        } catch (_err) {
          fail("metadata must be valid JSON");
        }
      } else {
        request[field] = values;
      }
      continue;
    }
    const raw = decodeFormField(values, field);
    if (NUMERIC_FORM_FIELDS.has(field)) {
      const num = Number(raw.trim());
      if (!Number.isFinite(num)) fail("form field " + field + " must be a number");
      request[field] = num;
      continue;
    }
    request[field] = raw;
  }
  return request;
}

function upstreamTaskID(value, label) {
  const id = trimmed(value);
  if (!/^[A-Za-z0-9_.:-]{1,200}$/.test(id)) fail(label + " task id is invalid");
  return id;
}

function envelopeData(body) {
  if (!isObject(body)) return body;
  if (isObject(body.data) && body.id === undefined && body.task_id === undefined) return body.data;
  return body;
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
  const error = data.error;
  if (isObject(error)) return sanitizeReason(error.message || error.code, ctx);
  if (error !== undefined && error !== null && error !== "") return sanitizeReason(error, ctx);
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

function authHeaders(ctx) {
  const apiKey = trimmed(ctx && ctx.apiKey);
  if (!apiKey) fail("channel API key is required");
  return {
    Authorization: "Bearer " + apiKey,
    Accept: "application/json",
  };
}

export function buildSubmitRequest(ctx) {
  const model = trimmed(ctx && ctx.upstreamModel) || trimmed(ctx && ctx.model);
  if (!model) fail("upstream model is required");
  if (!ctx || typeof ctx.publicTaskId !== "string" || !ctx.publicTaskId.trim()) fail("public task id is required");
  const parsed = normalizeRequest(ctx.requestBody, model);
  return {
    url: apiBase(ctx) + "/v1/videos",
    method: "POST",
    headers: Object.assign(authHeaders(ctx), {
      "Content-Type": "application/json",
      "X-Idempotency-Key": ctx.publicTaskId.trim(),
    }),
    body: upstreamBody(parsed.body, model, parsed.spec),
    noRetry: true,
  };
}

export function parseTaskResult(ctx, body) {
  if (!isObject(body)) return { status: "UNKNOWN" };
  const data = isObject(body.data) && body.data.status !== undefined ? body.data : body;
  if (!isObject(data)) return { status: "UNKNOWN" };
  const rawStatus = trimmed(data.status).toUpperCase();
  if (rawStatus === "SUCCESS" || rawStatus === "COMPLETED" || rawStatus === "SUCCEEDED") {
    return { status: "SUCCESS", progress: "100%", taskData: data };
  }
  if (
    rawStatus === "FAILURE" ||
    rawStatus === "FAILED" ||
    rawStatus === "CANCELLED" ||
    rawStatus === "CANCELED" ||
    rawStatus === "EXPIRED" ||
    rawStatus === "ERROR"
  ) {
    return { status: "FAILURE", reason: failureReason(data, ctx), taskData: data };
  }
  if (rawStatus === "NOT_START" || rawStatus === "SUBMITTED" || rawStatus === "QUEUED" || rawStatus === "PENDING") {
    return { status: "QUEUED", taskData: data };
  }
  if (rawStatus === "IN_PROGRESS" || rawStatus === "PROCESSING" || rawStatus === "RUNNING") {
    const res = { status: "IN_PROGRESS", taskData: data };
    const pct = progressValue(data.progress);
    if (pct) res.progress = pct;
    return res;
  }
  if (data.error) return { status: "FAILURE", reason: failureReason(data, ctx), taskData: data };
  return { status: "UNKNOWN", taskData: data };
}

export function parseSubmitResponse(ctx, response) {
  const code = response && (response.statusCode !== undefined ? response.statusCode : response.status);
  if (typeof code !== "number" || code < 200 || code >= 300) {
    fail("XDFD22 video submission failed" + (code ? " (HTTP " + code + ")" : ""));
  }
  const body = response.body;
  if (!isObject(body)) fail("XDFD22 submit response must be a JSON object");
  const data = envelopeData(body);
  if (isObject(body.error) && body.id === undefined && body.task_id === undefined) {
    fail(sanitizeReason(body.error.message || body.error.code, ctx));
  }
  if (isObject(data.error) && data.id === undefined && data.task_id === undefined) {
    fail(sanitizeReason(data.error.message || data.error.code, ctx));
  }
  const rawID = data.id !== undefined ? data.id : data.task_id;
  const submitted = {
    taskId: upstreamTaskID(rawID, "XDFD22 submit response"),
    taskData: data,
    state: { model: trimmed(ctx && (ctx.upstreamModel || ctx.model)) },
  };
  const immediate = parseTaskResult(ctx, data);
  if (immediate.status === "SUCCESS" || immediate.status === "FAILURE") {
    submitted.immediate = immediate;
  }
  return submitted;
}

export function buildQueryRequest(ctx) {
  const id = upstreamTaskID(ctx && ctx.taskId, "XDFD22 query");
  const base = apiBase(ctx);
  const headers = authHeaders(ctx);
  const taskUrl = base + "/v1/tasks/" + encodeURIComponent(id);
  // XDFD22 video-queue tasks (task_vq_*) that fail before entering /v1/tasks return
  // HTTP 404 on /v1/tasks/{id} while /v1/videos/{id} returns HTTP 200 with status
  // and failure details. Fall back to /v1/videos/{id} immediately on 404.
  if (id.indexOf("task_vq_") === 0 && typeof utils !== "undefined" && utils && typeof utils.fetch === "function") {
    try {
      const probe = utils.fetch({
        url: taskUrl,
        method: "GET",
        headers: headers,
      });
      if (probe && probe.status === 404) {
        return {
          url: base + "/v1/videos/" + encodeURIComponent(id),
          method: "GET",
          headers: headers,
        };
      }
    } catch (e) {
      // Keep the primary /v1/tasks/{id} endpoint if probing fails.
    }
  }
  return {
    url: taskUrl,
    method: "GET",
    headers: headers,
  };
}

export function extractUsage(ctx) {
  if (!ctx || ctx.usagePurpose === "billing_ratios") return {};
  const model = trimmed(ctx.upstreamModel) || trimmed(ctx.model);
  let parsed;
  try {
    parsed = normalizeRequest(ctx.requestBody, model);
  } catch (_err) {
    return {};
  }
  return parsed.usage;
}

export function extractUsageOnComplete(_task, _result, _body) {
  return null;
}

export function listArtifacts(task) {
  if (!task || task.status !== "SUCCESS") return [];
  return [{ key: "video", type: "video", mimeType: "video/mp4" }];
}

function resolveArtifactURL(rawUrl, base) {
  const value = trimmed(rawUrl);
  if (!value) return "";
  if (/^https?:\/\//i.test(value)) return value;
  if (value.charAt(0) === "/") return base + value;
  return "";
}

export function buildContentRequest(ctx) {
  if (!ctx || ctx.artifactKey !== "video") fail("artifact_not_found");
  const rawID = ctx.upstreamTaskId || (isObject(ctx.data) ? (ctx.data.task_id || ctx.data.id) : undefined);
  const id = upstreamTaskID(rawID, "XDFD22 content");
  const base = apiBase(ctx);
  const resp = utils.fetch({
    url: base + "/v1/tasks/" + encodeURIComponent(id) + "/artifacts",
    method: "GET",
    headers: authHeaders(ctx),
  });
  if (!resp || typeof resp.status !== "number" || resp.status < 200 || resp.status >= 300) {
    fail("XDFD22 artifact lookup failed (HTTP " + (resp ? resp.status : "unknown") + ")");
  }
  let body = resp.body;
  if (typeof body === "string") {
    try {
      body = JSON.parse(body);
    } catch (_err) {
      fail("XDFD22 artifact response was not valid JSON");
    }
  }
  if (!isObject(body)) fail("XDFD22 artifact response must be a JSON object");

  let contentUrl = "";
  if (Array.isArray(body.artifacts)) {
    for (let i = 0; i < body.artifacts.length; i += 1) {
      const item = body.artifacts[i];
      if (!isObject(item)) continue;
      if ((item.type === "video" || item.key === "video") && trimmed(item.content_url)) {
        contentUrl = resolveArtifactURL(item.content_url, base);
        if (contentUrl) break;
      }
    }
  }
  if (!contentUrl && trimmed(body.legacy_content_url)) {
    contentUrl = resolveArtifactURL(body.legacy_content_url, base);
  }
  if (!contentUrl) fail("artifact_not_found");

  // Signed artifact URL must be requested without upstream Authorization header.
  // Use GET so GET-signed links work for HEAD probes too (host streams headers only).
  return {
    url: contentUrl,
    method: "GET",
    credentialless: true,
  };
}

export const protocols = {
  openai_video: {
    decodeRequest: function (ctx) {
      if (ctx && ctx.stream) fail("Only asynchronous video creation is supported");
      const request = decodedBody(ctx && ctx.body);
      const model = trimmed(ctx && ctx.upstreamModel) || trimmed(ctx && ctx.model) || trimmed(request.model);
      if (!model) fail("model is required");
      const parsed = normalizeRequest(request, model);
      const body = parsed.body;
      const action =
        body.videos.length > 0 || body.audios.length > 0 || body.images.length > 1
          ? "reference_to_video"
          : body.first_frame || body.images.length > 0
            ? "image_to_video"
            : "text_to_video";
      const alias = trimmed(ctx && ctx.model) || model;
      return {
        kind: "submit",
        model: alias,
        action: action,
        requestBody: Object.assign({ model: alias }, body),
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
      const data = isObject(task && task.data) ? task.data : {};
      const output = {
        id: task && task.task_id,
        object: "video",
        model: (ctx && ctx.model) || (task && task.properties && task.properties.origin_model_name) || meta.key,
        status: (task && statuses[task.status]) || "unknown",
      };
      if (data.progress !== undefined) output.progress = data.progress;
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
          message: sanitizeReason(task.fail_reason, { apiKey: "" }),
        };
      }
      return output;
    },
  },
};

