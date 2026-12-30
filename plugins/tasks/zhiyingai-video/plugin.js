// Canvas Generation API v2.1.0 protocol overrides. The channel owns the catalog.
const STANDARD_RATIOS = ["16:9", "9:16", "1:1", "4:3", "3:4", "21:9"];
const RESOLUTIONS = ["360P", "480P", "720P", "768P", "1080P", "2K", "4K"];
const MEDIA_FIELDS = ["reference_images", "reference_videos", "reference_audios"];
const MEDIA_ALIAS_GROUPS = [
  ["images", "image_urls", "referenceImages"],
  ["videos", "referenceVideos"],
  ["audios", "referenceAudios"],
];
const FIRST_FRAME_FIELDS = ["first_frame", "first_frame_url", "first_frame_image", "firstFrame", "start_frame", "start_frame_url"];
const LAST_FRAME_FIELDS = ["last_frame", "last_frame_url", "last_frame_image", "lastFrame", "end_frame", "end_frame_url"];
const BARE_IMAGE_FIELDS = ["image", "image_url", "input_reference"];
const ALL_MEDIA_JSON_FIELDS = new Set([...MEDIA_FIELDS, ...MEDIA_ALIAS_GROUPS.flat(), "metadata"]);
const FILE_ID = /^file_[A-Za-z0-9_-]{16,100}$/;
const HTTPS_URL = /^https:\/\/[A-Za-z0-9](?:[A-Za-z0-9.-]*[A-Za-z0-9])?(?::443)?(?:[/?][^\s\\#]*)?$/i;
const TASK_ID = /^[A-Za-z0-9_-]{1,200}$/;

// Match the host's upper bounds for second and count facts.
const HOST_MAX_TASK_DURATION_SECONDS = 3600;
const HOST_MAX_USAGE_COUNT = 128;
const genericVideo = {
  duration: [1, HOST_MAX_TASK_DURATION_SECONDS, 5],
  resolutions: RESOLUTIONS,
  ratios: ["auto", ...STANDARD_RATIOS],
  refs: [HOST_MAX_USAGE_COUNT, HOST_MAX_USAGE_COUNT, HOST_MAX_USAGE_COUNT],
  httpsRefs: true,
  directMode: true,
  generateAudio: true,
};

const seedance20Official = { duration: [5, 15, 5], refs: [9, 3, 3, 12] };
const happywan = { resolutions: ["480P", "720P", "1080P"], refs: [50, 10, 10, 70], referenceVideoSecondsMax: 45, directMode: true };
const MODELS = {
  "seedance-2.0-official": seedance20Official,
  "seedance-2.0-fast-official": seedance20Official,
  "seedance-2.5-official": { duration: [5, 30, 30], refs: [30, 10, 10, 50] },
  "seedance-2.0-fast-discount": { duration: [4, 15, 15], refs: [9, 0, 0, 9], httpsRefs: true },
  muse: { duration: [5, 60, 5], seconds: [5, 10, 15, 20, 30, 40, 50, 60], refs: [8, 0, 1, 9], ratios: ["16:9", "9:16", "1:1"], httpsRefs: true },
  "happywan-rush": {
    ...happywan,
    duration: [2, 45, 45],
    resolutions: ["720P", "1080P"],
    ratios: ["auto", ...STANDARD_RATIOS],
    httpsRefs: true,
    generateAudio: true,
  },
  "seedance-2.0-special-98": { segment: "seedance-2.0-special-98", duration: [4, 15, 15], refs: [9, 0, 0, 9], httpsRefs: true },
  "seedance-2.5-line-1": {
    segment: "seedance25-line-1",
    duration: [4, 30, 30],
    resolutions: ["480P", "720P"],
    refs: [30, 10, 10, 50],
    referenceVideoSecondsMax: 30,
    httpsRefs: true,
    directMode: true,
  },
  "seedance-2.5-line2": {
    segment: "sd25-xl2",
    duration: [4, 30, 5],
    resolutions: ["480P", "720P", "1080P"],
    refs: [30, 10, 10, 50],
    referenceVideoSecondsMax: 45,
    httpsRefs: true,
    directMode: true,
    rejectAudioOnly: true,
  },
  "sd-2.5-fullblood-line1": {
    segment: "sd25-line1",
    duration: [5, 30, 30],
    resolutions: ["720P", "1080P", "4K"],
    refs: [30, 10, 10, 30],
    referenceVideoSecondsMax: 30,
    httpsRefs: true,
    directMode: true,
  },
  "sd-2.5-fullblood-line2": {
    duration: [5, 30, 30],
    resolutions: ["720P", "1080P"],
    ratios: ["21:9", "16:9", "1:1", "9:16"],
    refs: [10, 5, 5, 20],
    referenceVideoSecondsMax: 30,
    directMode: true,
    rejectAudioOnly: true,
  },
  "happywan-line1": { ...happywan, segment: "happywan-line1", duration: [4, 45, 5], httpsRefs: true, rejectAudioOnly: true },
  "happywan-special": { ...happywan, segment: "happywan-special", duration: [4, 45, 45], rejectAudioOnly: true },
  "happywan-deal": {
    ...happywan,
    segment: "happywan-deal",
    duration: [4, 45, 5],
    referenceVideoSecondsMax: 45.2,
    httpsRefs: true,
    rejectAudioOnly: true,
  },
  "seedance-2.0-mini-discount": {
    segment: "seedance20-mini-discount",
    duration: [4, 15, 15],
    resolutions: ["720P"],
    refs: [9, 0, 0, 9],
    httpsRefs: true,
  },
  "seedance-2.6-line1": {
    segment: "seedance26-line1",
    duration: [4, 30, 5],
    resolutions: ["720P"],
    refs: [30, 10, 10, 50],
    httpsRefs: true,
    generateAudio: "true_only",
  },
  "seedance-2.6-line1-full": {
    segment: "seedance26-line1-full",
    duration: [4, 30, 30],
    resolutions: ["720P", "1080P", "2K", "4K"],
    refs: [30, 10, 10, 30],
    referenceVideoSecondsMax: 30,
    httpsRefs: true,
    generateAudio: "true_only",
  },
  "seedance-2.6-line2": {
    segment: "seedance26-line2",
    duration: [4, 30, 5],
    resolutions: ["720P"],
    refs: [10, 5, 5, 20],
    httpsRefs: true,
    generateAudio: "true_only",
  },
  "seedance-2.6-line3": {
    segment: "seedance26-line3",
    duration: [4, 30, 30],
    resolutions: ["720P"],
    refs: [10, 0, 5, 15],
    httpsRefs: true,
    generateAudio: "true_only",
  },
  "happywan-prime": {
    ...happywan,
    segment: "happywan-prime",
    duration: [2, 45, 45],
    ratios: ["adaptive", ...STANDARD_RATIOS],
    referenceVideoSecondsMax: 30,
    httpsRefs: true,
    generateAudio: true,
    directMode: false,
    referenceModes: ["reference", "frames"],
    framesAsOrderedRefs: true,
  },
  "kling-4.5": {
    segment: "kling-45",
    duration: [3, 45, 5],
    resolutions: ["480P", "1080P"],
    defaultResolution: "480P",
    ratios: ["auto", ...STANDARD_RATIOS],
    refs: [6, 0, 0, 6],
    httpsRefs: true,
  },
  "kling-4.5-1080p": {
    segment: "kling-45-1080p",
    duration: [3, 45, 45],
    resolutions: ["1080P"],
    defaultResolution: "1080P",
    ratios: ["16:9", "9:16"],
    refs: [2, 0, 0, 2],
    httpsRefs: true,
    framesAsOrderedRefs: true,
    imagesAreFrames: true,
  },
  "kling-45-reference-480p": {
    segment: "kling-45-reference-480p",
    duration: [3, 45, 45],
    resolutions: ["480P", "1080P"],
    defaultResolution: "480P",
    ratios: ["auto", ...STANDARD_RATIOS],
    refs: genericVideo.refs,
    httpsRefs: true,
    generateAudio: "true_only",
    promptModes: ["precision", "director"],
    languages: ["auto", "ja", "en"],
  },
};

export const meta = {
  apiVersion: 1,
  key: "zhiyingai-video",
  name: "智赢 AI 视频",
  description: { en: "Zhiying AI video generation from text or reference media", zh: "智赢 AI 文本和参考素材视频生成" },
  version: "1.5.2",
  author: { name: "new-api contributors" },
  baseUrl: "https://zhiyingai.org",
  models: [],
  modelRouting: "channel",
  modelDiscovery: { protocol: "openai", path: "/v1/models" },
  fetchMode: "per_task",
  protocols: ["openai_video"],
  requiredCapabilities: ["task-submit-no-retry@1"],
  usageSchema: {
    count: { type: "number", unit: "count", unitLabel: { en: "video", zh: "条" }, description: { en: "Video generation unit price", zh: "视频生成单价" } },
    seconds: { type: "number", unit: "second", description: { en: "Video generation unit price", zh: "视频生成单价" } },
    resolution: {
      enum: RESOLUTIONS,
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
    input_images: { type: "number", unit: "count", unitLabel: { en: "image", zh: "张" }, description: { en: "Input image unit price", zh: "输入图片单价" } },
    input_videos: { type: "number", unit: "count", unitLabel: { en: "video", zh: "段" }, description: { en: "Input video unit price", zh: "输入视频单价" } },
    input_audios: { type: "number", unit: "count", unitLabel: { en: "audio", zh: "段" }, description: { en: "Input audio unit price", zh: "输入音频单价" } },
    input_video_seconds: { type: "number", unit: "second", description: { en: "Input video unit price", zh: "输入视频单价" } },
  },
  // The pricing matrix requires all tiers; examples do not enable unsupported upstream resolutions.
  usageExamples: RESOLUTIONS.map((resolution) => ({
    label: resolution,
    facts: { count: 1, seconds: 5, resolution, input_images: 0, input_videos: 0, input_audios: 0, input_video_seconds: 0 },
  })),
};

function isObject(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function selectedModel(ctx) {
  const name = ctx.upstreamModel || ctx.model;
  if (typeof name !== "string" || !name.trim()) throw new Error("video model is required");
  return name;
}

function modelSpec(name) {
  if (Object.prototype.hasOwnProperty.call(MODELS, name)) return MODELS[name];
  const sd26Line = typeof name === "string" ? /^seedance-2\.6-(line-?\d+(?:-[a-z0-9]+)*)$/i.exec(name.trim()) : null;
  if (sd26Line) return { ...genericVideo, segment: "seedance26-" + sd26Line[1].toLowerCase() };
  return genericVideo;
}

function billingResolution(value) {
  if (typeof value !== "string") return "";
  const tier = value.trim().toUpperCase();
  switch (tier) {
    case "360":
    case "480":
    case "720":
    case "768":
    case "1080":
      return tier + "P";
    case "1088P":
      return "1080P";
    case "1440P":
      return "2K";
    case "2160P":
      return "4K";
    default:
      return tier;
  }
}

function validDuration(value, spec) {
  return Number.isInteger(value) && value >= spec.duration[0] && value <= spec.duration[1] && (!spec.seconds || spec.seconds.includes(value));
}

function normalizeMediaRef(rawRef, spec, fieldName) {
  const ref = typeof rawRef === "string" ? rawRef : isObject(rawRef) && typeof rawRef.url === "string" ? rawRef.url : null;
  if (typeof ref !== "string" || (!FILE_ID.test(ref) && !(spec.httpsRefs && ref.length <= 8192 && HTTPS_URL.test(ref))))
    throw new Error(fieldName + " must contain valid references for the selected model");
  return ref;
}

function normalizeRequestWithFacts(req, name) {
  if (!isObject(req)) throw new Error("video request must be a JSON object");
  if (req.metadata !== undefined && !isObject(req.metadata)) throw new Error("metadata must be an object");
  const metadata = req.metadata || {};
  const value = (field) => (req[field] === undefined ? metadata[field] : req[field]);
  const spec = modelSpec(name);
  const ratios = spec.ratios || STANDARD_RATIOS;
  const tiers = spec.resolutions || ["720P"];
  const prompt = req.prompt;
  if (typeof prompt !== "string" || !prompt.trim()) throw new Error("prompt is required");

  let sizeTier;
  let sizeRatio;
  if (req.size !== undefined) {
    const size = typeof req.size === "string" ? req.size.trim() : "";
    const dimensions = /^(\d{1,4})x(\d{1,4})$/i.exec(size);
    if (dimensions) {
      const width = Number(dimensions[1]);
      const height = Number(dimensions[2]);
      sizeTier = billingResolution(String(Math.min(width, height)) + "P");
      sizeRatio = ratios.find((ratio) => {
        const sides = ratio.split(":");
        return width > 0 && height > 0 && width * Number(sides[1]) === height * Number(sides[0]);
      });
      if (!sizeRatio) throw new Error("size has an unsupported aspect ratio");
    } else {
      sizeTier = billingResolution(size);
    }
    if (!tiers.includes(sizeTier)) throw new Error("size has an unsupported resolution");
  }
  const explicitTier = value("resolution");
  const tier = explicitTier === undefined ? sizeTier || spec.defaultResolution || "720P" : billingResolution(explicitTier);
  if (!tiers.includes(tier)) throw new Error("resolution is not supported by the selected model");
  const explicitRatio = value("aspect_ratio");
  const explicitRatioAlias = value("ratio");
  if (explicitRatio !== undefined && explicitRatioAlias !== undefined && explicitRatio !== explicitRatioAlias)
    throw new Error("ratio conflicts with aspect_ratio");
  let resolvedRatio = explicitRatio === undefined ? explicitRatioAlias : explicitRatio;
  if (typeof resolvedRatio === "string" && resolvedRatio.trim().toLowerCase() === "adaptive") {
    resolvedRatio = ratios.includes("adaptive") ? "adaptive" : ratios.includes("auto") ? "auto" : sizeRatio || "16:9";
  }
  const ratio = resolvedRatio === undefined ? sizeRatio || "16:9" : resolvedRatio;
  if (!ratios.includes(ratio)) throw new Error("aspect_ratio is not supported by the selected model");
  if ((sizeTier && sizeTier !== tier) || (sizeRatio && sizeRatio !== ratio)) throw new Error("size conflicts with resolution or aspect_ratio");

  const requested = req.duration ?? req.seconds ?? metadata.duration ?? metadata.seconds;
  const duration = requested === undefined ? spec.duration[2] : typeof requested === "string" && /^\d{1,4}$/.test(requested) ? Number(requested) : requested;
  if (!validDuration(duration, spec)) throw new Error("duration is not supported by the selected model");
  if (req.duration !== undefined && req.seconds !== undefined && String(req.duration) !== String(req.seconds))
    throw new Error("seconds conflicts with duration");
  if (value("n") !== undefined && value("n") !== 1 && value("n") !== "1") throw new Error("only one output video is supported");

  const hasBareImage = BARE_IMAGE_FIELDS.some((field) => value(field) !== undefined);
  const firstFrameValues = FIRST_FRAME_FIELDS.map((field) => value(field)).filter((v) => v !== undefined);
  const lastFrameValues = LAST_FRAME_FIELDS.map((field) => value(field)).filter((v) => v !== undefined);
  const contentRefs = { reference_images: [], reference_videos: [], reference_audios: [] };
  const contentFirstFrames = [];
  const contentLastFrames = [];
  if (Array.isArray(metadata.content)) {
    for (const item of metadata.content) {
      if (!isObject(item)) continue;
      if (item.role === "first_frame" && isObject(item.image_url)) contentFirstFrames.push(item.image_url.url);
      else if (item.role === "last_frame" && isObject(item.image_url)) contentLastFrames.push(item.image_url.url);
      else if (item.role === "first_frame" || item.role === "last_frame")
        throw new Error("frame inputs are not supported; use reference_images for reference media");
      else if (item.type === "image_url" && isObject(item.image_url)) contentRefs.reference_images.push(item.image_url.url);
      else if (item.type === "video_url" && isObject(item.video_url)) contentRefs.reference_videos.push(item.video_url.url);
      else if (item.type === "audio_url" && isObject(item.audio_url)) contentRefs.reference_audios.push(item.audio_url.url);
    }
  }
  const hasFrameInput =
    hasBareImage || firstFrameValues.length > 0 || lastFrameValues.length > 0 || contentFirstFrames.length > 0 || contentLastFrames.length > 0;
  if (hasFrameInput && !spec.framesAsOrderedRefs) {
    throw new Error("frame inputs are not supported; use reference_images for reference media");
  }
  if (hasBareImage) {
    throw new Error("frame inputs are not supported; use first_frame/last_frame or reference_images");
  }
  if (firstFrameValues.length + contentFirstFrames.length > 1 || lastFrameValues.length + contentLastFrames.length > 1) {
    throw new Error("at most one first_frame and one last_frame are supported");
  }
  const rawFirstFrame = firstFrameValues.length ? firstFrameValues[0] : contentFirstFrames[0];
  const rawLastFrame = lastFrameValues.length ? lastFrameValues[0] : contentLastFrames[0];
  if (rawLastFrame !== undefined && rawFirstFrame === undefined) {
    throw new Error("last_frame requires first_frame");
  }

  const body = { model: name, prompt, resolution: tier.toLowerCase(), duration, aspect_ratio: ratio };
  const usingExplicitFrames = rawFirstFrame !== undefined;
  let billableInputImages = 0;

  if (usingExplicitFrames) {
    const hasAnyRefField = MEDIA_FIELDS.some((field, idx) => {
      if (value(field) !== undefined) return true;
      if (MEDIA_ALIAS_GROUPS[idx].some((alias) => value(alias) !== undefined)) return true;
      return contentRefs[field].length > 0;
    });
    if (hasAnyRefField) throw new Error("frame inputs cannot be combined with reference media");
    const frames = [normalizeMediaRef(rawFirstFrame, spec, "first_frame")];
    if (rawLastFrame !== undefined) frames.push(normalizeMediaRef(rawLastFrame, spec, "last_frame"));
    if (new Set(frames).size !== frames.length) throw new Error("frame inputs must not contain duplicate references");
    body.reference_images = frames;
  } else {
    let total = 0;
    for (let i = 0; i < MEDIA_FIELDS.length; i++) {
      const field = MEDIA_FIELDS[i];
      const directRefs = value(field);
      const aliasValues = MEDIA_ALIAS_GROUPS[i].map((alias) => value(alias)).filter((v) => v !== undefined);
      const hasContentRefs = contentRefs[field].length > 0;
      const providedCount = (directRefs !== undefined ? 1 : 0) + aliasValues.length + (hasContentRefs ? 1 : 0);
      if (providedCount > 1)
        throw new Error(field + " cannot be combined with aliases or metadata.content media");
      const refs = directRefs !== undefined ? directRefs : aliasValues.length ? aliasValues[0] : hasContentRefs ? contentRefs[field] : undefined;
      if (refs === undefined) continue;
      if (!Array.isArray(refs) || refs.length > spec.refs[i]) throw new Error(field + " exceeds the selected model's limit or is not an array");
      const normalizedRefs = refs.map((rawRef) => normalizeMediaRef(rawRef, spec, field));
      if (new Set(normalizedRefs).size !== normalizedRefs.length) throw new Error(field + " must not contain duplicate references");
      total += normalizedRefs.length;
      if (normalizedRefs.length) body[field] = normalizedRefs;
    }
    if (spec.refs[3] !== undefined && total > spec.refs[3]) throw new Error("total reference media exceeds the selected model's limit");
    if (spec.rejectAudioOnly && body.reference_audios && !body.reference_images && !body.reference_videos)
      throw new Error("reference audio requires a reference image or video for the selected model");
    billableInputImages = (body.reference_images || []).length;
  }

  const generateAudio = value("generate_audio");
  if (generateAudio !== undefined) {
    if (!spec.generateAudio || typeof generateAudio !== "boolean") throw new Error("generate_audio must be a boolean supported by the selected model");
    if (spec.generateAudio === "true_only" && generateAudio !== true) throw new Error("generate_audio cannot be disabled for the selected model");
    body.generate_audio = generateAudio;
  }

  if (spec.promptModes) {
    const promptMode = value("prompt_mode");
    if (promptMode !== undefined) {
      if (tier !== "480P" || !spec.promptModes.includes(promptMode))
        throw new Error("prompt_mode is not supported by the selected model or resolution");
      body.prompt_mode = promptMode;
    }
  }

  if (spec.languages) {
    const language = value("language");
    if (language !== undefined) {
      if (tier !== "1080P" || !spec.languages.includes(language))
        throw new Error("language is not supported by the selected model or resolution");
      body.language = language;
    }
  }

  const requestedRefMode = value("reference_mode");
  if (spec.referenceModes) {
    if (requestedRefMode !== undefined) {
      if (!spec.referenceModes.includes(requestedRefMode)) throw new Error("reference_mode is not supported by the selected model");
      if (usingExplicitFrames && requestedRefMode !== "frames")
        throw new Error("first_frame/last_frame inputs conflict with reference_mode");
      body.reference_mode = requestedRefMode;
    } else if (usingExplicitFrames && spec.referenceModes.includes("frames")) {
      body.reference_mode = "frames";
    }
    if (body.reference_mode === "frames") {
      if (body.reference_videos || body.reference_audios)
        throw new Error("frames mode cannot be combined with reference_videos or reference_audios");
      if ((body.reference_images || []).length > 2)
        throw new Error("frames mode accepts at most 2 images");
      billableInputImages = 0;
    }
  } else if (requestedRefMode !== undefined) {
    if (!spec.directMode || requestedRefMode !== "multi_reference") throw new Error("reference_mode is not supported by the selected model");
    body.reference_mode = requestedRefMode;
  }

  const imgProcessing = value("reference_image_processing");
  if (imgProcessing !== undefined) {
    if (!spec.directMode || imgProcessing !== "direct") throw new Error("reference_image_processing is not supported by the selected model");
    body.reference_image_processing = imgProcessing;
  }

  if (spec.imagesAreFrames) billableInputImages = 0;
  return { body, billableInputImages };
}

function normalizeRequest(req, name) {
  return normalizeRequestWithFacts(req, name).body;
}

function generationEndpoint(ctx, name) {
  const segment = modelSpec(name).segment;
  const root = (ctx.baseUrl || meta.baseUrl).replace(/\/+$/, "");
  const apiRoot = /:\/\/[^/]+(?:\/.*)?\/v1$/.test(root) ? root : root + "/v1";
  return apiRoot + (segment ? "/" + segment : "") + "/generations";
}

function requestHeaders(ctx) {
  if (typeof ctx.apiKey !== "string" || !ctx.apiKey.trim()) throw new Error("channel API key is required");
  return { Authorization: "Bearer " + ctx.apiKey, Accept: "application/json" };
}

export function buildSubmitRequest(ctx) {
  const name = selectedModel(ctx);
  if (typeof ctx.publicTaskId !== "string" || !/^[A-Za-z0-9_-]{8,200}$/.test(ctx.publicTaskId))
    throw new Error("a valid public task ID is required for idempotency");
  return {
    url: generationEndpoint(ctx, name),
    method: "POST",
    noRetry: true,
    headers: { ...requestHeaders(ctx), "Content-Type": "application/json", "Idempotency-Key": ctx.publicTaskId },
    body: normalizeRequest(ctx.requestBody, name),
  };
}

export function buildQueryRequest(ctx) {
  if (typeof ctx.taskId !== "string" || !TASK_ID.test(ctx.taskId)) throw new Error("invalid upstream video task ID");
  return { url: generationEndpoint(ctx, selectedModel(ctx)) + "/" + ctx.taskId, method: "GET", headers: requestHeaders(ctx) };
}

function resultURL(body) {
  if (!isObject(body) || body.status !== "succeeded" || body.delivery_status === "retrieving" || body.delivery_status === "delayed") return "";
  return typeof body.result_url === "string" && body.result_url.length <= 8192 && HTTPS_URL.test(body.result_url) ? body.result_url : "";
}

function stripPublicURLsAndSecrets(value) {
  let text = typeof value === "string" ? value.trim() : typeof value === "number" ? String(value) : "";
  if (!text) return "";
  text = text.replace(/https?:\/\/[^\s"'<>)\]}，。；！？、]+/gi, " ");
  text = text.replace(/Bearer\s+\S+/gi, "Bearer [redacted]").replace(/\bsk-[A-Za-z0-9_-]{4,}/g, "[redacted]");
  text = text.replace(/\(\s*\)|\[\s*\]|（\s*）/g, "").replace(/\s{2,}/g, " ").replace(/\s+([,.;:!?，。；！？、])/g, "$1").replace(/^[\s:：,;；，、\-—]+|[\s:：,;；，、\-—]+$/g, "").trim();
  return text.slice(0, 400);
}

function extractUpstreamError(body, fallback) {
  if (isObject(body)) {
    const err = body.error;
    const raw = isObject(err)
      ? err.message || err.msg || err.detail || err.code
      : typeof err === "string"
        ? err
        : body.fail_reason || body.failReason || body.error_message || body.reason || body.message || body.msg;
    const cleaned = stripPublicURLsAndSecrets(raw);
    if (cleaned) return cleaned;
  }
  return fallback;
}

export function parseTaskResult(_ctx, body) {
  if (!isObject(body) || (body.object !== undefined && body.object !== "video")) return { status: "UNKNOWN" };
  if (body.status === "failed") return { status: "FAILURE", reason: extractUpstreamError(body, "Upstream video generation failed") };
  if (body.status === "canceled") return { status: "FAILURE", reason: extractUpstreamError(body, "Upstream video generation was canceled") };
  if (body.delivery_status === "retrieving" || body.delivery_status === "delayed") return { status: "IN_PROGRESS" };
  switch (body.status) {
    case "created":
    case "queued":
    case "pending":
      return { status: "QUEUED" };
    case "processing":
    case "review":
      return { status: "IN_PROGRESS" };
    case "succeeded":
      return resultURL(body) ? { status: "SUCCESS", progress: "100%" } : { status: "UNKNOWN" };
    default:
      return { status: "UNKNOWN" };
  }
}

export function parseSubmitResponse(ctx, response) {
  const body = response && response.body;
  if (!response || !Number.isInteger(response.statusCode) || response.statusCode < 200 || response.statusCode >= 300 || !isObject(body) || body.error)
    throw new Error(extractUpstreamError(body, "upstream rejected video creation"));
  const taskId = typeof body.id === "string" ? body.id : typeof body.task_id === "string" ? body.task_id : "";
  if (!taskId || !TASK_ID.test(taskId) || (body.object !== undefined && body.object !== "video"))
    throw new Error("upstream video creation response did not return a valid task ID");
  let submittedSeconds;
  if (isObject(ctx?.requestBody)) {
    try {
      const u = extractUsage(ctx);
      if (typeof u?.seconds === "number" && Number.isFinite(u.seconds) && u.seconds > 0) {
        submittedSeconds = u.seconds;
      }
    } catch {}
  }
  const parsed = {
    taskId,
    ...(submittedSeconds !== undefined ? { state: { submittedSeconds } } : {}),
  };
  // The dedicated submit operations only promise an accepted task ID.
  if (body.status === undefined) return parsed;
  const result = parseTaskResult(ctx, body);
  if (result.status === "UNKNOWN") throw new Error("upstream video creation response returned an invalid status or result URL");
  if (result.status === "SUCCESS" || result.status === "FAILURE") {
    parsed.immediate = result;
    parsed.taskData = { status: body.status, result_url: resultURL(body), duration: body.duration, resolution: body.resolution };
    if (result.status === "SUCCESS") {
      const seconds = measuredReferenceVideoSeconds(body.usage, modelSpec(selectedModel(ctx)));
      if (seconds !== undefined) parsed.taskData.usage = { input_video_seconds: seconds };
    }
  }
  return parsed;
}

export function extractUsage(ctx) {
  if (ctx.usagePurpose === "billing_ratios") return {};
  const { body, billableInputImages } = normalizeRequestWithFacts(ctx.requestBody, selectedModel(ctx));
  // References are opaque file IDs or URLs; Canvas validates container, size and media duration.
  // Do not bill self-reported reference seconds or reuse the output duration as input duration.
  // First/last frame inputs (and frame-only models) must never be billed as input_images.
  return {
    count: 1,
    seconds: body.duration,
    resolution: billingResolution(body.resolution),
    input_images: billableInputImages,
    input_videos: (body.reference_videos || []).length,
    input_audios: (body.reference_audios || []).length,
    input_video_seconds: 0,
  };
}

function measuredReferenceVideoSeconds(usage, spec) {
  if (!spec.refs[1] || !isObject(usage)) return undefined;
  const limit = spec.referenceVideoSecondsMax ?? HOST_MAX_TASK_DURATION_SECONDS;
  return [usage.reference_video_seconds, usage.input_video_seconds, usage.input_seconds].find((seconds) => Number.isFinite(seconds) && seconds >= 0 && seconds <= limit);
}

export function extractUsageOnComplete(ctx, result, body) {
  if (!result || result.status !== "SUCCESS" || !isObject(body)) return null;
  const spec = modelSpec(selectedModel(ctx));
  const facts = { count: 1 };
  if (validDuration(body.duration, spec)) {
    const submitted = ctx?.state?.submittedSeconds;
    facts.seconds =
      typeof submitted === "number" && Number.isFinite(submitted) && submitted > 0
        ? Math.max(body.duration, submitted)
        : body.duration;
  }
  const tier = billingResolution(body.resolution);
  if ((spec.resolutions || ["720P"]).includes(tier)) facts.resolution = tier;
  const inputSeconds = measuredReferenceVideoSeconds(body.usage, spec);
  if (inputSeconds !== undefined) facts.input_video_seconds = inputSeconds;
  return facts;
}

export function listArtifacts(task) {
  return task.status === "SUCCESS" && resultURL(task.data) ? [{ key: "video", type: "video", mimeType: "video/mp4" }] : [];
}

export function buildContentRequest(ctx) {
  const url = ctx.artifactKey === "video" ? resultURL(ctx.data) : "";
  if (!url) throw new Error("artifact_not_found");
  return { url, method: ctx.clientRequest?.method || "GET", credentialless: true };
}

export const protocols = {
  openai_video: {
    decodeRequest: function (ctx) {
      let input;
      if (ctx.body?.kind === "json") {
        input = ctx.body.value;
      } else if (ctx.body?.kind === "multipart") {
        if (ctx.body.files?.length) throw new Error("file bytes are not supported; use a Canvas file ID in reference media");
        input = Object.create(null);
        for (const [field, values] of Object.entries(ctx.body.fields || {})) {
          if (values.length !== 1) throw new Error("multipart video fields must be provided once");
          if (ALL_MEDIA_JSON_FIELDS.has(field)) {
            try {
              input[field] = JSON.parse(values[0]);
            } catch {
              throw new Error("multipart reference media and metadata must be valid JSON");
            }
          } else if (field === "generate_audio" && (values[0] === "true" || values[0] === "false")) {
            input[field] = values[0] === "true";
          } else {
            input[field] = values[0];
          }
        }
      } else {
        throw new Error("JSON or multipart body required");
      }
      const body = normalizeRequest(input, selectedModel(ctx));
      // A channel alias may resolve only after decoding. Apply the final model's defaults at submission.
      if (!ctx.upstreamModel) {
        if ((input.duration ?? input.seconds ?? input.metadata?.duration ?? input.metadata?.seconds) === undefined) delete body.duration;
        if (input.size === undefined && input.resolution === undefined && input.metadata?.resolution === undefined) delete body.resolution;
        const rawRatio = input.aspect_ratio ?? input.ratio ?? input.metadata?.aspect_ratio ?? input.metadata?.ratio;
        if (typeof rawRatio === "string" && rawRatio.trim().toLowerCase() === "adaptive") body.aspect_ratio = rawRatio;
        for (const field of ["prompt_mode", "language"]) {
          const requested = input[field] === undefined ? input.metadata?.[field] : input[field];
          if (requested !== undefined && body[field] === undefined) body[field] = requested;
        }
      }
      const action = MEDIA_FIELDS.some((field) => body[field]) ? "reference_to_video" : "text_to_video";
      return { kind: "submit", model: ctx.model, action, requestBody: { ...body, model: ctx.model } };
    },
    render: function (_ctx, task) {
      const output = { object: "video" };
      if (Number.isInteger(task.data?.duration) && task.data.duration > 0 && task.data.duration <= HOST_MAX_TASK_DURATION_SECONDS) output.seconds = String(task.data.duration);
      if (task.status === "FAILURE") {
        output.error = {
          code: "video_generation_failed",
          message: stripPublicURLsAndSecrets(task.fail_reason) || extractUpstreamError(task.data, "Upstream video generation did not complete"),
        };
      }
      return output;
    },
  },
};
