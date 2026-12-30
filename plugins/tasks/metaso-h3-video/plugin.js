/** 对外提供 OpenAI 视频入口，上游使用秘塔原生 v2 统一视频接口（MiniMax-H3 / HappyWan / Seedance 2.0 & 2.5）。 */
export const meta = {
  apiVersion: 1,
  key: "metaso-h3-video",
  name: "Metaso MiniMax H3 Video",
  icon: "MiniMax.Color",
  description: {
    en: "Metaso native v2 video generation (MiniMax-H3, HappyWan, Seedance 2.0/2.5) with multimodal references",
    zh: "秘塔原生 v2 视频生成（MiniMax-H3、HappyWan、Seedance 2.0/2.5），支持多媒体参考输入",
  },
  version: "2.0.0",
  author: { name: "lysimportant/forknewapi" },
  website: "https://metaso.cn/minimax-h3/api-docs",
  baseUrl: "https://metaso.cn/api/minimax",
  allowedHosts: ["metaso.cn:443", "b.metaso.cn:443"],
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
      enum: ["360P", "480P", "720P", "768P", "1080P", "2K", "4K"],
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
    input_video_seconds: {
      type: "number",
      unit: "second",
      description: { en: "Input video unit price", zh: "输入视频单价" },
    },
    input_audios: {
      type: "number",
      unit: "count",
      unitLabel: { en: "audio", zh: "段" },
      description: { en: "Input audio unit price", zh: "输入音频单价" },
    },
  },
  usageExamples: [
    {
      label: "text · 360P · 5s",
      facts: { count: 1, seconds: 5, resolution: "360P", input_images: 0, input_videos: 0, input_video_seconds: 0, input_audios: 0 },
    },
    {
      label: "text · 480P · 5s",
      facts: { count: 1, seconds: 5, resolution: "480P", input_images: 0, input_videos: 0, input_video_seconds: 0, input_audios: 0 },
    },
    {
      label: "multimodal · 768P · 5s",
      facts: { count: 1, seconds: 5, resolution: "768P", input_images: 1, input_videos: 1, input_video_seconds: 0, input_audios: 1 },
    },
  ],
};

const DEFAULT_MODEL = "MiniMax-H3";
const MAX_INPUT_VIDEO_SECONDS = 3600;
const MAX_SETTLE_SECONDS = 45;
const MIN_SETTLE_SECONDS = 2;
const MAX_SETTLE_IMAGES = 50;
const ALL_RESOLUTIONS = new Set(["360p", "480p", "720p", "768p", "1080p", "2k", "4k"]);
const RATIOS = ["adaptive", "21:9", "16:9", "4:3", "1:1", "3:4", "9:16"];

const H3_LEGACY_SIZES = {
  "854x480": "480p",
  "480x854": "480p",
  "1280x720": "768p",
  "720x1280": "768p",
  "1920x1080": "1080p",
  "1080x1920": "1080p",
  "1792x1024": "2k",
  "1024x1792": "2k",
};

const STANDARD_LEGACY_SIZES = {
  "854x480": "480p",
  "480x854": "480p",
  "832x480": "480p",
  "480x832": "480p",
  "1280x720": "720p",
  "720x1280": "720p",
  "1920x1080": "1080p",
  "1080x1920": "1080p",
};

const MODEL_SPECS = {
  "minimax-h3": {
    upstreamModel: "MiniMax-H3",
    kind: "h3",
    sizes: ["480p", "768p", "1080p", "2k"],
    sizeMap: { "480p": "480p", "768p": "768P", "1080p": "1080p", "2k": "2K" },
    legacySizes: H3_LEGACY_SIZES,
    defaultSize: "480p",
    minSeconds: 4,
    maxSeconds: 30,
    maxSecondsBySize: { "2k": 15 },
    maxImages: 9,
    maxVideos: 3,
    maxAudios: 3,
    maxTotal: 15,
    allowFrameRefImageMix: true,
    allowFrameMediaMix: false,
    supportsFastMode: true,
    supportsContextIR: true,
    supportsTopLevelAudio: true,
    supportsModelParameters: false,
    watermarkFalseOnly: false,
  },
  happywan: {
    upstreamModel: "happywan",
    kind: "happywan",
    sizes: ["480p", "720p", "1080p"],
    sizeMap: { "480p": "480p", "720p": "720p", "1080p": "1080p" },
    legacySizes: STANDARD_LEGACY_SIZES,
    defaultSize: "720p",
    minSeconds: 2,
    maxSeconds: 45,
    maxSecondsBySize: {},
    maxImages: 50,
    maxVideos: 10,
    maxAudios: 10,
    maxTotal: 70,
    allowFrameRefImageMix: false,
    allowFrameMediaMix: false,
    supportsFastMode: false,
    supportsContextIR: false,
    supportsTopLevelAudio: false,
    supportsModelParameters: true,
    watermarkFalseOnly: false,
  },
  "seedance-2.0-mini": {
    upstreamModel: "seedance-2.0-mini",
    kind: "seedance",
    sizes: ["480p", "720p"],
    sizeMap: { "480p": "480p", "720p": "720p" },
    legacySizes: STANDARD_LEGACY_SIZES,
    defaultSize: "720p",
    minSeconds: 4,
    maxSeconds: 15,
    maxSecondsBySize: {},
    maxImages: 9,
    maxVideos: 3,
    maxAudios: 3,
    maxTotal: 15,
    allowFrameRefImageMix: false,
    allowFrameMediaMix: false,
    supportsFastMode: false,
    supportsContextIR: false,
    supportsTopLevelAudio: false,
    supportsModelParameters: false,
    watermarkFalseOnly: true,
  },
  "seedance-2.0-fast": {
    upstreamModel: "seedance-2.0-fast",
    kind: "seedance",
    sizes: ["480p", "720p"],
    sizeMap: { "480p": "480p", "720p": "720p" },
    legacySizes: STANDARD_LEGACY_SIZES,
    defaultSize: "720p",
    minSeconds: 4,
    maxSeconds: 15,
    maxSecondsBySize: {},
    maxImages: 9,
    maxVideos: 3,
    maxAudios: 3,
    maxTotal: 15,
    allowFrameRefImageMix: false,
    allowFrameMediaMix: false,
    supportsFastMode: false,
    supportsContextIR: false,
    supportsTopLevelAudio: false,
    supportsModelParameters: false,
    watermarkFalseOnly: true,
  },
  "seedance-2.0": {
    upstreamModel: "seedance-2.0",
    kind: "seedance",
    sizes: ["480p", "720p", "1080p", "4k"],
    sizeMap: { "480p": "480p", "720p": "720p", "1080p": "1080p", "4k": "4k" },
    legacySizes: STANDARD_LEGACY_SIZES,
    defaultSize: "720p",
    minSeconds: 4,
    maxSeconds: 15,
    maxSecondsBySize: {},
    maxImages: 9,
    maxVideos: 3,
    maxAudios: 3,
    maxTotal: 15,
    allowFrameRefImageMix: false,
    allowFrameMediaMix: false,
    supportsFastMode: false,
    supportsContextIR: false,
    supportsTopLevelAudio: false,
    supportsModelParameters: false,
    watermarkFalseOnly: true,
  },
  "seedance-2.5": {
    upstreamModel: "seedance-2.5",
    kind: "seedance",
    sizes: ["480p", "720p", "1080p"],
    sizeMap: { "480p": "480p", "720p": "720p", "1080p": "1080p" },
    legacySizes: STANDARD_LEGACY_SIZES,
    defaultSize: "720p",
    minSeconds: 4,
    maxSeconds: 30,
    maxSecondsBySize: {},
    maxImages: 30,
    maxVideos: 10,
    maxAudios: 10,
    maxTotal: 50,
    allowFrameRefImageMix: false,
    allowFrameMediaMix: false,
    supportsFastMode: false,
    supportsContextIR: false,
    supportsTopLevelAudio: false,
    supportsModelParameters: false,
    watermarkFalseOnly: true,
  },
};

/** 去除字符串两端空白；空值统一返回空字符串。 */
function trimmed(value) {
  return typeof value === "string" ? value.trim() : String(value || "").trim();
}

/** 根据渠道模型 ID 解析能力规格；未知未来视频模型保留原始大小写透传给上游。 */
function resolveModelSpec(rawModel) {
  const exact = trimmed(rawModel) || DEFAULT_MODEL;
  const lower = exact.toLowerCase();
  if (lower === "minimax-h3-image") {
    throw new Error("MiniMax-H3-Image is an image model and is not supported by metaso-h3-video");
  }
  if (Object.prototype.hasOwnProperty.call(MODEL_SPECS, lower)) {
    return MODEL_SPECS[lower];
  }
  return {
    upstreamModel: exact,
    kind: "dynamic",
    sizes: ["480p", "720p", "768p", "1080p", "2k", "4k"],
    sizeMap: { "480p": "480p", "720p": "720p", "768p": "768P", "1080p": "1080p", "2k": "2K", "4k": "4k" },
    legacySizes: STANDARD_LEGACY_SIZES,
    defaultSize: "720p",
    minSeconds: 2,
    maxSeconds: 45,
    maxSecondsBySize: {},
    maxImages: 50,
    maxVideos: 10,
    maxAudios: 10,
    maxTotal: 70,
    allowFrameRefImageMix: false,
    allowFrameMediaMix: false,
    supportsFastMode: true,
    supportsContextIR: true,
    supportsTopLevelAudio: true,
    supportsModelParameters: false,
    watermarkFalseOnly: false,
  };
}

/** 迁移旧域名与 OpenAI 兼容地址；自定义代理保留主机与路径前缀。 */
function apiBase(ctx) {
  let base = trimmed(ctx.baseUrl || meta.baseUrl).replace(/\/+$/, "");
  if (!/^https?:\/\/[^\s/?#@]+(?:\/[^\s?#]*)?$/.test(base))
    throw new Error("channel base URL must be an HTTP(S) API base without credentials, query or fragment");
  if (/^https:\/\/metaso\.cn$/i.test(base)) base = meta.baseUrl;
  if (/^https:\/\/(?:b\.)?metaso\.cn\/api\/openai(?:\/v1(?:\/videos)?)?$/i.test(base)) base = meta.baseUrl;
  return base.replace(/\/(?:v2(?:\/video_generation)?|v1(?:\/videos)?)$/i, "") + "/v2";
}

/** 校验公开 HTTP(S) URL。 */
function publicHTTPURL(value, field) {
  if (typeof value !== "string" || !/^https?:\/\/[^\s]+$/i.test(value.trim())) throw new Error(field + " must be a public HTTP(S) URL");
  return value.trim();
}

/** 校验媒体输入 URL：允许公开 HTTP(S) URL 与当前账号的 mm_file://<file_id>。 */
function mediaURL(value, field) {
  let url = value;
  if (value && typeof value === "object" && !Array.isArray(value)) {
    const urlField = field === "images" ? "image_url" : field === "videos" ? "video_url" : field === "audios" ? "audio_url" : "image_url";
    url = value[urlField] === undefined ? value.url : value[urlField];
    if (url && typeof url === "object" && !Array.isArray(url)) url = url.url;
  }
  const text = typeof url === "string" ? url.trim() : "";
  if (/^https?:\/\/[^\s]+$/i.test(text) || /^mm_file:\/\/[A-Za-z0-9._-]+$/.test(text)) return text;
  throw new Error(field + " items must be public HTTP(S) URLs or mm_file:// IDs");
}

/** 读取单值、数组或 JSON 数组中的媒体 URL。 */
function mediaList(value, field) {
  if (value === undefined || value === null || value === "") return [];
  let source = value;
  if (typeof source === "string" && source.trim().startsWith("[")) {
    try {
      source = JSON.parse(source);
    } catch {
      throw new Error(field + " must be a JSON array");
    }
  }
  const values = Array.isArray(source) ? source : [source];
  return values.map(function (item) {
    return mediaURL(item, field);
  });
}

/** 解析 JSON、表单或 multipart 请求；秘塔原生合同不接受文件上传。 */
function decodedBody(body) {
  if (!body || !["json", "form", "multipart"].includes(body.kind)) throw new Error("JSON, form, or multipart body required");
  if (body.kind === "json") {
    if (!body.value || typeof body.value !== "object" || Array.isArray(body.value)) throw new Error("JSON object required");
    return Object.assign({}, body.value);
  }
  if ((body.files || []).length) throw new Error("Metaso native v2 requires public HTTP(S) URLs or mm_file:// IDs; file uploads are unsupported");
  const request = {};
  for (const key of Object.keys(body.fields || {})) {
    const values = body.fields[key];
    if (!Array.isArray(values) || values.length !== 1) throw new Error(key + " must be provided once");
    request[key] = values[0];
  }
  return request;
}

/** JSON 和表单共用 metadata 解析，拒绝错误类型以免静默丢弃参数。 */
function requestMetadata(request) {
  let metadata = request.metadata;
  if (metadata === undefined || metadata === null) return {};
  if (typeof metadata === "string") {
    try {
      metadata = JSON.parse(metadata);
    } catch {
      throw new Error("metadata must be a JSON object string");
    }
  }
  if (!metadata || typeof metadata !== "object" || Array.isArray(metadata)) throw new Error("metadata must be a JSON object");
  return metadata;
}

/** 顶层原生参数与 Canvas metadata 参数使用同一套读取规则。 */
function parameter(request, metadata, key) {
  if (request[key] !== undefined && metadata[key] !== undefined && JSON.stringify(request[key]) !== JSON.stringify(metadata[key])) {
    throw new Error(key + " conflicts with metadata." + key);
  }
  return request[key] === undefined ? metadata[key] : request[key];
}

function strictBoolean(value, key) {
  if (value === "true" || value === "false") value = value === "true";
  if (typeof value !== "boolean") throw new Error(key + " must be a boolean");
  return value;
}

function mediaItem(type, url, role) {
  return { type, [type]: { url: mediaURL(url, type === "video_url" ? "videos" : type === "audio_url" ? "audios" : "images") }, role };
}

/** 保留原生 content 的角色；兼容旧请求、首尾帧简写字段与 Canvas 多媒体字段。 */
function contentInputs(request, metadata) {
  let supplied = parameter(request, metadata, "content");
  if (typeof supplied === "string") {
    try {
      supplied = JSON.parse(supplied);
    } catch {
      throw new Error("content must be a JSON array");
    }
  }
  if (supplied !== undefined && !Array.isArray(supplied)) throw new Error("content must be an array");
  const content = (supplied || []).map(function (item) {
    if (typeof item === "string") return { type: "text", text: item };
    if (!item || typeof item !== "object" || Array.isArray(item)) throw new Error("invalid content item");
    if (["text", "input_text"].includes(item.type) && typeof item.text === "string") return { type: "text", text: item.text };
    const type = { input_image: "image_url", input_video: "video_url", input_audio: "audio_url" }[item.type] || item.type;
    const roles = { image_url: ["first_frame", "last_frame", "reference_image"], video_url: ["reference_video"], audio_url: ["reference_audio"] };
    if (!roles[type]) throw new Error("unsupported content type");
    const role = item.role === undefined ? roles[type][0] : item.role;
    if (!roles[type].includes(role)) throw new Error("unsupported " + type + " role");
    return mediaItem(type, item[type] || item.url, role);
  });
  const prompt = trimmed(request.prompt || request.input);
  if (
    !content.some(function (item) {
      return item.type === "text" && trimmed(item.text);
    }) &&
    prompt
  )
    content.unshift({ type: "text", text: prompt });
  const videos = mediaList(request.videos || request.reference_videos || metadata.reference_video, "videos").concat(mediaList(request.video, "videos"));
  const audios = mediaList(request.audios || request.reference_audios || metadata.reference_audio, "audios").concat(mediaList(request.audio, "audios"));
  const images = mediaList(request.images || request.reference_images, "images");
  const mode = trimmed(request.mode);
  const referenceMode =
    mode === "omni_reference" ||
    mode === "multi_reference" ||
    request.reference_images !== undefined ||
    videos.length > 0 ||
    audios.length > 0 ||
    images.length > 2;
  images.forEach(function (url, index) {
    content.push(mediaItem("image_url", url, referenceMode ? "reference_image" : index === 0 ? "first_frame" : "last_frame"));
  });
  for (const url of mediaList(request.input_reference, "images").concat(mediaList(request.image, "images")))
    content.push(mediaItem("image_url", url, "first_frame"));
  for (const role of ["first_frame", "last_frame"]) {
    const shortVal = parameter(request, metadata, role);
    const imgVal = parameter(request, metadata, role + "_image");
    if (shortVal !== undefined && imgVal !== undefined && JSON.stringify(shortVal) !== JSON.stringify(imgVal)) {
      throw new Error(role + " conflicts with " + role + "_image");
    }
    const url = shortVal !== undefined ? shortVal : imgVal;
    if (url !== undefined && url !== null && url !== "") content.push(mediaItem("image_url", url, role));
  }
  for (const url of videos) content.push(mediaItem("video_url", url, "reference_video"));
  for (const url of audios) content.push(mediaItem("audio_url", url, "reference_audio"));
  if (
    !content.some(function (item) {
      return item.type === "text" && trimmed(item.text);
    })
  )
    throw new Error("content requires a non-empty text item or prompt");
  for (const role of ["first_frame", "last_frame"]) {
    if (
      content.filter(function (item) {
        return item.role === role;
      }).length > 1
    )
      throw new Error("content accepts at most one " + role);
  }
  return content;
}

/** 将清晰度标签或旧版像素尺寸归一化为计费档位和上游请求尺寸。 */
function normalizeSize(value, spec) {
  const raw = trimmed(value).toLowerCase();
  const size = spec.sizes.includes(raw) ? raw : spec.legacySizes[raw];
  if (!size || !spec.sizes.includes(size)) {
    throw new Error("size must be one of " + spec.sizes.join(", ") + " for " + spec.upstreamModel);
  }
  return { size, upstreamSize: spec.sizeMap[size] || size };
}

/** 解析提示词、时长、尺寸、比例和多媒体引用，输出计费事实。 */
function normalizeRequest(request, model) {
  if (!request || typeof request !== "object" || Array.isArray(request)) throw new Error("request body must be an object");
  const spec = resolveModelSpec(model);
  const metadata = requestMetadata(request);
  const content = contentInputs(request, metadata);
  if (request.seconds === undefined && request.duration === undefined) throw new Error("seconds or duration is required");
  if (request.seconds !== undefined && request.duration !== undefined && Number(request.seconds) !== Number(request.duration))
    throw new Error("seconds and duration conflict");
  const rawSeconds = request.seconds === undefined ? request.duration : request.seconds;
  const seconds = Number(rawSeconds);
  if (
    (typeof rawSeconds !== "number" && typeof rawSeconds !== "string") ||
    !Number.isSafeInteger(seconds) ||
    seconds < spec.minSeconds ||
    seconds > spec.maxSeconds
  ) {
    throw new Error("seconds must be an integer between " + spec.minSeconds + " and " + spec.maxSeconds + " for " + spec.upstreamModel);
  }
  const resolution = parameter(request, metadata, "resolution");
  const rawSize = request.size === undefined ? resolution : request.size;
  const alternateSize = request.size === undefined ? undefined : resolution;
  const normalizedSize = normalizeSize(rawSize || spec.defaultSize, spec);
  if (alternateSize !== undefined && normalizeSize(alternateSize, spec).size !== normalizedSize.size) throw new Error("size and resolution conflict");
  const size = normalizedSize.size;
  const sizeMaxSeconds = spec.maxSecondsBySize[size];
  if (sizeMaxSeconds !== undefined && seconds > sizeMaxSeconds) {
    throw new Error(size.toUpperCase() + " supports at most " + sizeMaxSeconds + " seconds for " + spec.upstreamModel);
  }
  const images = content.filter(function (item) {
    return item.type === "image_url";
  });
  const videos = content.filter(function (item) {
    return item.type === "video_url";
  });
  const audios = content.filter(function (item) {
    return item.type === "audio_url";
  });
  const frameImages = images.filter(function (item) {
    return item.role === "first_frame" || item.role === "last_frame";
  });
  const refImages = images.filter(function (item) {
    return item.role === "reference_image";
  });
  if (frameImages.length > 0) {
    if (!spec.allowFrameMediaMix && (videos.length > 0 || audios.length > 0)) {
      throw new Error("first_frame/last_frame cannot be mixed with reference_video or reference_audio");
    }
    if (!spec.allowFrameRefImageMix && refImages.length > 0) {
      throw new Error(spec.upstreamModel + " does not allow mixing first_frame/last_frame with reference_image");
    }
  }
  const total = images.length + videos.length + audios.length;
  if (images.length > spec.maxImages) throw new Error("multimodal references cannot exceed " + spec.maxImages + " images for " + spec.upstreamModel);
  if (videos.length > spec.maxVideos) throw new Error("multimodal references cannot exceed " + spec.maxVideos + " videos for " + spec.upstreamModel);
  if (audios.length > spec.maxAudios) throw new Error("multimodal references cannot exceed " + spec.maxAudios + " audios for " + spec.upstreamModel);
  if (total > spec.maxTotal) throw new Error("multimodal references cannot exceed " + spec.maxTotal + " items for " + spec.upstreamModel);
  const explicitRatio = parameter(request, metadata, "ratio");
  const aspectRatio = parameter(request, metadata, "aspect_ratio");
  if (explicitRatio !== undefined && aspectRatio !== undefined && explicitRatio !== aspectRatio) throw new Error("ratio and aspect_ratio conflict");
  const rawSizeKey = trimmed(rawSize).toLowerCase();
  const pixelRatio =
    spec.legacySizes[rawSizeKey] && /^\d+x\d+$/.test(rawSizeKey) ? (Number(rawSizeKey.split("x")[0]) > Number(rawSizeKey.split("x")[1]) ? "16:9" : "9:16") : "";
  const ratio = trimmed(explicitRatio === undefined ? aspectRatio : explicitRatio) || pixelRatio || (images.length || videos.length ? "adaptive" : "16:9");
  if (!RATIOS.includes(ratio)) throw new Error("unsupported ratio");
  if (ratio === "adaptive" && !images.length && !videos.length) throw new Error("ratio adaptive requires an image or video input");
  return {
    spec,
    content,
    metadata,
    ratio,
    seconds,
    size,
    upstreamSize: normalizedSize.upstreamSize,
    images,
    videos,
    audios,
    input_images: images.length,
    input_videos: videos.length,
    input_audios: audios.length,
  };
}

/** 读取并校验 HappyWan model_parameters 对象及顶层简写字段。 */
function buildModelParameters(request, metadata) {
  let base = parameter(request, metadata, "model_parameters");
  if (typeof base === "string") {
    try {
      base = JSON.parse(base);
    } catch {
      throw new Error("model_parameters must be a JSON object string");
    }
  }
  if (base !== undefined && (!base || typeof base !== "object" || Array.isArray(base))) {
    throw new Error("model_parameters must be a JSON object");
  }
  const params = Object.assign({}, base || {});
  const audio = parameter(request, metadata, "generate_audio");
  if (audio !== undefined) {
    const parsedAudio = strictBoolean(audio, "generate_audio");
    if (params.generate_audio !== undefined && strictBoolean(params.generate_audio, "model_parameters.generate_audio") !== parsedAudio) {
      throw new Error("generate_audio conflicts with model_parameters.generate_audio");
    }
    params.generate_audio = parsedAudio;
  } else if (params.generate_audio !== undefined) {
    params.generate_audio = strictBoolean(params.generate_audio, "model_parameters.generate_audio");
  }
  const seed = parameter(request, metadata, "seed");
  if (seed !== undefined) {
    const parsedSeed = Number(seed);
    if (!Number.isSafeInteger(parsedSeed) || parsedSeed < 0 || parsedSeed > 2147483647) {
      throw new Error("seed must be an integer between 0 and 2147483647");
    }
    if (params.seed !== undefined && Number(params.seed) !== parsedSeed) {
      throw new Error("seed conflicts with model_parameters.seed");
    }
    params.seed = parsedSeed;
  } else if (params.seed !== undefined) {
    const parsedSeed = Number(params.seed);
    if (!Number.isSafeInteger(parsedSeed) || parsedSeed < 0 || parsedSeed > 2147483647) {
      throw new Error("model_parameters.seed must be an integer between 0 and 2147483647");
    }
    params.seed = parsedSeed;
  }
  const outputFormat = parameter(request, metadata, "output_format");
  if (outputFormat !== undefined) {
    const fmt = trimmed(outputFormat).toLowerCase();
    if (fmt !== "mp4") throw new Error("output_format must be mp4");
    params.output_format = fmt;
  } else if (params.output_format !== undefined) {
    const fmt = trimmed(params.output_format).toLowerCase();
    if (fmt !== "mp4") throw new Error("model_parameters.output_format must be mp4");
    params.output_format = fmt;
  }
  return Object.keys(params).length > 0 ? params : undefined;
}

/** 把内部请求转换为秘塔原生 v2 JSON，保留显式 false 与模型级扩展参数。 */
function upstreamBody(request, model) {
  const facts = normalizeRequest(request, model);
  const spec = facts.spec;
  const body = {
    model: spec.upstreamModel,
    content: facts.content,
    resolution: facts.upstreamSize,
    duration: facts.seconds,
    ratio: facts.ratio,
  };
  const fastMode = parameter(request, facts.metadata, "fast_mode");
  if (fastMode !== undefined) {
    const val = strictBoolean(fastMode, "fast_mode");
    if (!spec.supportsFastMode && val) throw new Error("fast_mode is not supported by " + spec.upstreamModel);
    if (spec.supportsFastMode) body.fast_mode = val;
  }
  const contextIR = parameter(request, facts.metadata, "context_ir_enabled");
  if (contextIR !== undefined) {
    const val = strictBoolean(contextIR, "context_ir_enabled");
    if (!spec.supportsContextIR && val) throw new Error("context_ir_enabled is not supported by " + spec.upstreamModel);
    if (spec.supportsContextIR) body.context_ir_enabled = val;
  }
  const tailFrame = parameter(request, facts.metadata, "generate_tail_frame");
  if (tailFrame !== undefined) {
    body.generate_tail_frame = strictBoolean(tailFrame, "generate_tail_frame");
  }
  const watermark = parameter(request, facts.metadata, "aigc_watermark");
  if (watermark !== undefined) {
    const val = strictBoolean(watermark, "aigc_watermark");
    if (spec.watermarkFalseOnly && val) throw new Error("aigc_watermark=true is not supported by " + spec.upstreamModel);
    body.aigc_watermark = val;
  }
  if (spec.supportsTopLevelAudio) {
    const audio = parameter(request, facts.metadata, "generate_audio");
    if (audio !== undefined) body.generate_audio = strictBoolean(audio, "generate_audio");
  }
  if (spec.supportsModelParameters) {
    const modelParams = buildModelParameters(request, facts.metadata);
    if (modelParams) body.model_parameters = modelParams;
  }
  const callback = parameter(request, facts.metadata, "callback_url");
  if (callback !== undefined) body.callback_url = publicHTTPURL(callback, "callback_url");
  return { body, facts };
}

/** 生成秘塔视频创建请求；提交结果未知时禁止宿主自动重试。 */
export function buildSubmitRequest(ctx) {
  const built = upstreamBody(ctx.requestBody, ctx.upstreamModel || ctx.model);
  const headers = {
    Authorization: "Bearer " + ctx.apiKey,
    "Content-Type": "application/json",
    Accept: "application/json",
  };
  if (typeof ctx.publicTaskId === "string" && /^[A-Za-z0-9_-]{1,150}$/.test(ctx.publicTaskId)) {
    headers["Idempotency-Key"] = "metaso-" + ctx.publicTaskId;
  }
  return {
    url: apiBase(ctx) + "/video_generation",
    method: "POST",
    headers,
    body: built.body,
    noRetry: true,
  };
}

/** 解析秘塔创建响应中的上游任务 ID。 */
export function parseSubmitResponse(ctx, response) {
  const body = response && response.body;
  if (!body || typeof body !== "object" || Array.isArray(body)) throw new Error("upstream video response must be a JSON object");
  if (response.statusCode !== undefined && (response.statusCode < 200 || response.statusCode >= 300))
    throw new Error("upstream video HTTP status " + response.statusCode);
  const failure = apiError(body);
  if (failure) throw new Error(failure.message);
  const taskId = body.task_id;
  if (typeof taskId !== "string" || !taskId.trim()) throw new Error("upstream video id is missing");
  let submittedSeconds;
  if (ctx?.requestBody && typeof ctx.requestBody === "object" && !Array.isArray(ctx.requestBody)) {
    try {
      const u = extractUsage(ctx);
      if (typeof u?.seconds === "number" && Number.isFinite(u.seconds) && u.seconds > 0) {
        submittedSeconds = u.seconds;
      }
    } catch {}
  }
  return {
    taskId,
    taskData: body,
    ...(submittedSeconds !== undefined ? { state: { submittedSeconds } } : {}),
  };
}

/** 返回提交阶段的冻结计费事实；倍率估算阶段不重复计费。 */
export function extractUsage(ctx) {
  const built = upstreamBody(ctx.requestBody, ctx.upstreamModel || ctx.model);
  if (ctx.usagePurpose === "billing_ratios") return {};
  // 参考视频时长在提交时未知，先按 0 冻结；成功后再由 task.usage.input_seconds 覆盖。
  return {
    count: 1,
    seconds: built.facts.seconds,
    resolution: built.facts.size.toUpperCase(),
    input_images: built.facts.input_images,
    input_videos: built.facts.input_videos,
    input_video_seconds: 0,
    input_audios: built.facts.input_audios,
  };
}

/** 从 v2 task.usage 结算已声明事实；输入视频按秒计费，音频时长不计费。 */
export function extractUsageOnComplete(ctx, result, body) {
  if (!result || result.status !== "SUCCESS") return null;
  const task = queryTask(body);
  if (!task) return null;
  const usage = task.usage || {};
  const facts = {};
  const size = trimmed(task.resolution).toLowerCase();
  if (ALL_RESOLUTIONS.has(size)) facts.resolution = size.toUpperCase();
  const seconds = usage.output_seconds === undefined ? task.duration : usage.output_seconds;
  if (typeof seconds === "number" && Number.isFinite(seconds) && seconds >= MIN_SETTLE_SECONDS && seconds <= MAX_SETTLE_SECONDS) {
    const submitted = ctx?.state?.submittedSeconds;
    facts.seconds =
      typeof submitted === "number" && Number.isFinite(submitted) && submitted > 0
        ? Math.max(seconds, submitted)
        : seconds;
  }
  const images = usage.input_image_count;
  if (typeof images === "number" && Number.isSafeInteger(images) && images >= 0 && images <= MAX_SETTLE_IMAGES) facts.input_images = images;
  const videoSeconds = usage.input_seconds;
  if (typeof videoSeconds === "number" && Number.isFinite(videoSeconds) && videoSeconds > 0 && videoSeconds <= MAX_INPUT_VIDEO_SECONDS)
    facts.input_video_seconds = videoSeconds;
  if (!Object.keys(facts).length) return null;
  facts.count = 1;
  return facts;
}

/** 构造秘塔任务查询请求。 */
export function buildQueryRequest(ctx) {
  return {
    url: apiBase(ctx) + "/query/video_generation/" + encodeURIComponent(ctx.taskId),
    method: "GET",
    headers: { Authorization: "Bearer " + ctx.apiKey, Accept: "application/json" },
  };
}

function queryTask(body) {
  const task = body && body.task;
  return task && typeof task === "object" && !Array.isArray(task) ? task : null;
}

function apiError(body) {
  if (body.error)
    return { code: Number(body.error.http_code || body.error.code || 0), message: trimmed(body.error.message) || "upstream video request failed" };
  if (body.base_resp && Number(body.base_resp.status_code) !== 0)
    return { code: Number(body.base_resp.status_code), message: trimmed(body.base_resp.status_msg) || "upstream video request failed" };
  return null;
}

function sanitizeError(raw) {
  return String(raw || "")
    .replace(/https?:\/\/[^\s"'<>)\]}，。；！？、]+/gi, " ")
    .replace(/Bearer\s+\S+/gi, "Bearer [redacted]")
    .replace(/\bsk-[A-Za-z0-9_-]{4,}/g, "[redacted]")
    .replace(/\s{2,}/g, " ")
    .trim();
}

/** 映射秘塔异步任务状态；未知状态保持未知，避免误报成功。 */
export function parseTaskResult(_ctx, body) {
  if (!body || typeof body !== "object" || Array.isArray(body)) return { status: "UNKNOWN", reason: "invalid video response" };
  const failure = apiError(body);
  if (failure) {
    if (failure.code === 408 || failure.code === 429 || (failure.code >= 500 && failure.code < 600)) throw new Error(failure.message);
    return { status: "FAILURE", reason: failure.message };
  }
  const task = queryTask(body);
  if (!task) return { status: "UNKNOWN", reason: "missing video task" };
  const raw = trimmed(task.status).toLowerCase();
  const status = {
    queued: "QUEUED",
    pending: "QUEUED",
    processing: "IN_PROGRESS",
    in_progress: "IN_PROGRESS",
    running: "IN_PROGRESS",
    succeeded: "SUCCESS",
    success: "SUCCESS",
    completed: "SUCCESS",
    failed: "FAILURE",
    failure: "FAILURE",
    cancelled: "FAILURE",
    canceled: "FAILURE",
    expired: "FAILURE",
  }[raw];
  if (!status) return { status: "UNKNOWN", reason: "unrecognized video status" };
  const result = { status };
  if (status === "FAILURE") result.reason = trimmed(task.error && task.error.message) || "upstream video generation failed";
  if (status === "SUCCESS") {
    result.url = publicHTTPURL(task.content && task.content.url, "video result");
    result.progress = "100%";
  } else {
    const progress = Number(task.progress);
    if (Number.isFinite(progress) && progress >= 0 && progress < 100) result.progress = progress + "%";
  }
  return result;
}

/** 宿主持久化的查询响应可能含一层旧版任务封装。 */
function artifactURL(ctx) {
  let body = (ctx && ctx.data) || {};
  if (body.data && body.data.task_id && Object.prototype.hasOwnProperty.call(body.data, "data")) body = body.data.data || {};
  const task = queryTask(body);
  return task && task.content ? trimmed(task.content.url) : "";
}

/** 成功任务声明一个视频制品，由宿主代理 task.content.url。 */
export function listArtifacts(task) {
  return task.status === "SUCCESS" && artifactURL(task) ? [{ key: "video", type: "video", mimeType: "video/mp4" }] : [];
}

/** 构造秘塔视频内容下载请求，不把供应商 URL 或凭据暴露给客户端。 */
export function buildContentRequest(ctx) {
  if (ctx.artifactKey !== "video") throw new Error("artifact_not_found");
  const url = artifactURL(ctx);
  if (!url) throw new Error("artifact_not_found");
  return {
    url: publicHTTPURL(url, "video result"),
    method: ctx.clientRequest.method,
    credentialless: true,
  };
}

/** 注册 OpenAI 视频入口，按渠道模型透传并兼容多种视频模型。 */
export const protocols = {
  openai_video: {
    decodeRequest: function (ctx) {
      const request = decodedBody(ctx.body);
      const built = upstreamBody(request, ctx.upstreamModel || ctx.model);
      const action =
        built.facts.videos.length || built.facts.audios.length || built.facts.images.length > 1
          ? "reference_to_video"
          : built.facts.images.length
            ? "image_to_video"
            : "text_to_video";
      return { kind: "submit", model: ctx.model, action: action, requestBody: Object.assign({}, request, { model: ctx.model }) };
    },
    render: function (_ctx, task) {
      const statuses = { NOT_START: "queued", SUBMITTED: "queued", QUEUED: "queued", IN_PROGRESS: "in_progress", SUCCESS: "completed", FAILURE: "failed" };
      const output = {
        id: task.task_id,
        object: "video",
        model: (task.properties || {}).origin_model_name || DEFAULT_MODEL,
        status: statuses[task.status] || "unknown",
      };
      const taskData = queryTask(task.data || {});
      if (taskData && Number.isInteger(taskData.duration) && taskData.duration > 0 && taskData.duration <= MAX_SETTLE_SECONDS) {
        output.seconds = String(taskData.duration);
      }
      if (task.status === "FAILURE") {
        const rawReason = task.fail_reason || (taskData && taskData.error && taskData.error.message) || "";
        output.error = {
          code: "video_generation_failed",
          message: sanitizeError(rawReason) || "Upstream video generation failed",
        };
      }
      return output;
    },
  },
};
