// Manju video request format: https://manju.my/docs/#m-seedance-2-5
const RATIOS = ["16:9", "9:16", "1:1", "4:3", "3:4", "21:9"];
const RESOLUTIONS = ["360P", "480P", "720P", "768P", "1080P", "2K", "4K"];
const IMAGE_BYTES = 15 * 1024 * 1024;
const FIRST_FRAME_FIELDS = ["first_frame", "first_frame_url", "firstFrame", "start_frame", "image"];
const LAST_FRAME_FIELDS = ["last_frame", "last_frame_url", "lastFrame", "end_frame"];
const REFERENCES = [
  { field: "reference_images", aliases: ["input_reference", "image_refs", "images", "image_urls", "referenceImages"], max: 30 },
  { field: "reference_videos", aliases: ["video_refs", "videos", "video_urls", "referenceVideos"], max: 10 },
  { field: "reference_audios", aliases: ["audio_refs", "audios", "audio_urls", "referenceAudios"], max: 10 },
];
const METADATA_TRANSPORT_KEYS = new Set([
  "content",
  "ratio",
  "aspect_ratio",
  "resolution",
  "seconds",
  "duration",
  "omni_reference_task_type",
  ...FIRST_FRAME_FIELDS,
  ...LAST_FRAME_FIELDS,
  ...REFERENCES.flatMap(({ field, aliases }) => [field, ...aliases]),
]);

export const meta = {
  apiVersion: 1,
  key: "manju",
  name: "Manju Video",
  description: { en: "Manju video generation from text, images, video and audio", zh: "Manju 文生视频与图像、视频、音频参考生成" },
  version: "1.3.1",
  author: { name: "new-api contributors" },
  baseUrl: "https://manju.my",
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
        "480P": { en: "480P", zh: "480P" }, "720P": { en: "720P", zh: "720P" },
        "768P": { en: "768P", zh: "768P" }, "1080P": { en: "1080P", zh: "1080P" },
        "2K": { en: "2K", zh: "2K" }, "4K": { en: "4K", zh: "4K" },
      },
      description: { en: "Output video resolution", zh: "输出视频分辨率" },
    },
    input_images: { type: "number", unit: "count", unitLabel: { en: "image", zh: "张" }, description: { en: "Input image unit price", zh: "输入图片单价" } },
    input_videos: { type: "number", unit: "count", unitLabel: { en: "video", zh: "段" }, description: { en: "Input video unit price", zh: "输入视频单价" } },
    input_audios: { type: "number", unit: "count", unitLabel: { en: "audio", zh: "段" }, description: { en: "Input audio unit price", zh: "输入音频单价" } },
    input_video_seconds: { type: "number", unit: "second", description: { en: "Input video unit price", zh: "输入视频单价" } },
  },
  // These are pricing tiers, not a claim that the generation endpoint accepts all seven.
  usageExamples: RESOLUTIONS.map((resolution) => ({
    label: resolution,
    facts: { count: 1, seconds: 5, resolution, input_images: 0, input_videos: 0, input_audios: 0, input_video_seconds: 0 },
  })),
};

function isObject(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

const MIN_SECONDS = 1;
const MAX_SECONDS = 3600;

function validSeconds(value) {
  return Number.isInteger(value) && value >= MIN_SECONDS && value <= MAX_SECONDS;
}

function multipartFields(fields) {
  const input = Object.create(null);
  for (const [name, values] of Object.entries(fields)) {
    if (!values.length) throw new Error("Missing multipart field value");
    const media = REFERENCES.some(({ field, aliases }) => field === name || aliases.includes(name));
    if (media && (values.length > 1 || !values[0].trim().startsWith("["))) {
      input[name] = values;
      continue;
    }
    if (values.length !== 1) throw new Error("Provide each video parameter only once");
    if (media || name === "metadata") {
      try {
        input[name] = JSON.parse(values[0]);
      } catch {
        throw new Error("Invalid JSON in multipart references or metadata");
      }
    } else {
      input[name] = values[0];
    }
  }
  return input;
}

function validReference(value, image) {
  if (typeof value !== "string") return false;
  if (image && value.startsWith("data:")) {
    const prefix = /^data:image\/(?:png|jpe?g|webp);base64,/i.exec(value);
    if (!prefix) return false;
    const data = value.slice(prefix[0].length);
    return data.length <= IMAGE_BYTES / 3 * 4 && data.length % 4 === 0 && /^[A-Za-z0-9+/]+={0,2}$/.test(data);
  }
  return value.length <= 8192 && /^https?:\/\/[a-z0-9][a-z0-9.-]*(?::(?:80|443))?(?:[/?][^\s\\#]*)?$/i.test(value);
}

function extractRefURL(value, nestedKey) {
  if (typeof value === "string") return value;
  if (!isObject(value)) return value;
  if (typeof value.url === "string") return value.url;
  if (nestedKey && value[nestedKey] !== undefined) return extractRefURL(value[nestedKey]);
  if (value.image_url !== undefined) return extractRefURL(value.image_url);
  return value;
}

function appendUnique(target, items) {
  for (const item of items) {
    if (!target.includes(item)) target.push(item);
  }
}

function collectSourceRefs(source) {
  const result = { reference_images: [], reference_videos: [], reference_audios: [] };
  for (const { field, aliases, max } of REFERENCES) {
    const names = [field, ...aliases].filter((name) => source[name] !== undefined && source[name] !== null);
    if (!names.length) continue;
    if (names.length > 1) throw new Error("Provide only one spelling of " + field);
    let refs = source[names[0]];
    if (names[0] === "input_reference" && typeof refs === "string") refs = [refs];
    if (!Array.isArray(refs)) throw new Error("Invalid or too many references in " + field);
    const normalized = refs.map((ref) => extractRefURL(ref));
    if (normalized.length > max || normalized.some((ref) => !validReference(ref, field === "reference_images"))) {
      throw new Error("Invalid or too many references in " + field);
    }
    result[field] = normalized;
  }
  return result;
}

function collectFrameURLs(source) {
  let firstFrame = "";
  for (const name of FIRST_FRAME_FIELDS) {
    if (source[name] === undefined || source[name] === null) continue;
    const raw = Array.isArray(source[name]) && source[name].length === 1 ? source[name][0] : source[name];
    const url = extractRefURL(raw);
    if (!validReference(url, true)) throw new Error("Invalid or too many references in reference_images");
    if (firstFrame && firstFrame !== url) throw new Error("Conflicting first frame reference");
    firstFrame = url;
  }
  let lastFrame = "";
  for (const name of LAST_FRAME_FIELDS) {
    if (source[name] === undefined || source[name] === null) continue;
    const raw = Array.isArray(source[name]) && source[name].length === 1 ? source[name][0] : source[name];
    const url = extractRefURL(raw);
    if (!validReference(url, true)) throw new Error("Invalid or too many references in reference_images");
    if (lastFrame && lastFrame !== url) throw new Error("Conflicting last frame reference");
    lastFrame = url;
  }
  return { firstFrame, lastFrame };
}

function extractMetadataTransport(metadata) {
  const out = {
    reference_images: [],
    reference_videos: [],
    reference_audios: [],
    firstFrame: "",
    lastFrame: "",
    remaining: {},
  };
  for (const [key, value] of Object.entries(metadata)) {
    if (!METADATA_TRANSPORT_KEYS.has(key)) {
      out.remaining[key] = value;
    }
  }
  if (metadata.seconds !== undefined) out.seconds = metadata.seconds;
  if (metadata.duration !== undefined) out.duration = metadata.duration;
  if (metadata.ratio !== undefined) out.ratio = metadata.ratio;
  if (metadata.aspect_ratio !== undefined) out.aspect_ratio = metadata.aspect_ratio;
  if (metadata.resolution !== undefined) out.resolution = metadata.resolution;

  if (metadata.content !== undefined) {
    if (!Array.isArray(metadata.content)) throw new Error("Metadata content must be an array");
    for (const item of metadata.content) {
      if (!isObject(item)) throw new Error("Metadata content entries must be JSON objects");
      if (item.type === "text") continue;
      if (item.type === "image_url") {
        const url = extractRefURL(item, "image_url");
        if (!validReference(url, true)) throw new Error("Invalid reference image URL in metadata.content");
        const role = typeof item.role === "string" ? item.role.trim() : "";
        if (role === "first_frame") {
          if (out.firstFrame && out.firstFrame !== url) throw new Error("Conflicting first frame reference");
          out.firstFrame = url;
        } else if (role === "last_frame") {
          if (out.lastFrame && out.lastFrame !== url) throw new Error("Conflicting last frame reference");
          out.lastFrame = url;
        } else {
          out.reference_images.push(url);
        }
        continue;
      }
      if (item.type === "video_url") {
        const url = extractRefURL(item, "video_url");
        if (!validReference(url, false)) throw new Error("Invalid reference video URL in metadata.content");
        out.reference_videos.push(url);
        continue;
      }
      if (item.type === "audio_url") {
        const url = extractRefURL(item, "audio_url");
        if (!validReference(url, false)) throw new Error("Invalid reference audio URL in metadata.content");
        out.reference_audios.push(url);
      }
    }
  }

  const metaRefs = collectSourceRefs(metadata);
  const metaFrames = collectFrameURLs(metadata);
  if (metaFrames.firstFrame) {
    if (out.firstFrame && out.firstFrame !== metaFrames.firstFrame) throw new Error("Conflicting first frame reference");
    out.firstFrame = metaFrames.firstFrame;
  }
  if (metaFrames.lastFrame) {
    if (out.lastFrame && out.lastFrame !== metaFrames.lastFrame) throw new Error("Conflicting last frame reference");
    out.lastFrame = metaFrames.lastFrame;
  }
  appendUnique(out.reference_images, metaRefs.reference_images);
  appendUnique(out.reference_videos, metaRefs.reference_videos);
  appendUnique(out.reference_audios, metaRefs.reference_audios);
  return out;
}

// Build the wire body and the billing facts from the same validated input.
// Protocol transport fields inside metadata (content/ratio/resolution/etc.) are translated
// to Manju native fields, while remaining custom customer keys pass through in body.metadata.
function videoRequest(ctx, input, files) {
  const model = ctx.upstreamModel || ctx.model;
  if (typeof model !== "string" || !model.trim() || /[\x00-\x1f\x7f]/.test(model)) throw new Error("Invalid Manju model ID");
  if (!isObject(input)) throw new Error("Video request must be a JSON object");
  if (input.callback_url !== undefined) throw new Error("Manju does not support callback_url");
  const prompt = input.prompt;
  if (typeof prompt !== "string" || !prompt.trim()) throw new Error("Prompt must be a non-empty string");

  let metaTransport = null;
  if (input.metadata !== undefined && input.metadata !== null) {
    if (!isObject(input.metadata)) throw new Error("Metadata must be a JSON object");
    metaTransport = extractMetadataTransport(input.metadata);
  }

  if (input.seconds !== undefined && input.duration !== undefined && String(input.seconds) !== String(input.duration))
    throw new Error("Conflicting seconds and duration");
  let seconds = input.seconds === undefined ? input.duration : input.seconds;
  if (seconds === undefined && metaTransport) {
    seconds = metaTransport.seconds === undefined ? metaTransport.duration : metaTransport.seconds;
  }
  if (seconds === undefined) seconds = 5;
  if (typeof seconds === "string" && /^\d{1,4}$/.test(seconds)) seconds = Number(seconds);
  if (!validSeconds(seconds)) throw new Error("Video duration must be an integer from 1 to 3600 seconds");

  let resolution = input.resolution === undefined && metaTransport ? metaTransport.resolution : input.resolution;
  if (resolution !== undefined) {
    if (typeof resolution !== "string" || !["720p", "1080p"].includes(resolution.trim().toLowerCase()))
      throw new Error("This Manju video request supports 720p or 1080p");
    resolution = resolution.trim().toLowerCase();
  }

  let ratio = input.ratio === undefined ? input.aspect_ratio : input.ratio;
  if (input.aspect_ratio !== undefined && input.ratio !== undefined && input.aspect_ratio !== input.ratio) {
    throw new Error("Invalid or conflicting video ratio");
  }
  if (typeof ratio === "string" && ratio.trim().toLowerCase() === "adaptive") {
    ratio = "16:9";
  }
  if (input.size !== undefined && !["720p", "720P", "1080p", "1080P"].includes(input.size)) {
    const match = typeof input.size === "string" && /^(\d{3,4})x(\d{3,4})$/i.exec(input.size);
    const shortSide = match ? Math.min(Number(match[1]), Number(match[2])) : 0;
    if (shortSide !== 720 && shortSide !== 1080) throw new Error("Unsupported Manju video size");
    const sizeResolution = shortSide === 1080 ? "1080p" : "720p";
    if (resolution !== undefined && resolution !== sizeResolution) throw new Error("Conflicting resolution and size");
    resolution = sizeResolution;
    const sizeRatio = RATIOS.find((item) => {
      const [w, h] = item.split(":");
      return Number(match[1]) * Number(h) === Number(match[2]) * Number(w);
    });
    if (!sizeRatio || (ratio !== undefined && sizeRatio !== ratio)) throw new Error("Invalid size or conflicting ratio");
    ratio = sizeRatio;
  } else if (typeof input.size === "string" && ["720p", "720P", "1080p", "1080P"].includes(input.size)) {
    const sizeResolution = input.size.toLowerCase();
    if (resolution !== undefined && resolution !== sizeResolution) throw new Error("Conflicting resolution and size");
    resolution = sizeResolution;
  }
  if (resolution === undefined) resolution = "720p";
  if (ratio === undefined && metaTransport) {
    const metaRatio = metaTransport.ratio === undefined ? metaTransport.aspect_ratio : metaTransport.ratio;
    if (typeof metaRatio === "string" && metaRatio.trim()) {
      ratio = metaRatio.trim().toLowerCase() === "adaptive" ? "16:9" : metaRatio.trim();
    }
  }
  if (ratio === undefined) ratio = "16:9";
  if (!RATIOS.includes(ratio)) throw new Error("Invalid or conflicting video ratio");
  const body = { model, prompt, seconds, ratio, resolution };
  if (metaTransport && Object.keys(metaTransport.remaining).length > 0) {
    const json = JSON.stringify(metaTransport.remaining);
    if (json.length > 2048 || encodeURIComponent(json).replace(/%../g, "x").length > 2048) throw new Error("Metadata exceeds 2048 bytes");
    if (json.includes('"__fileRef":')) throw new Error("Reserved file reference in metadata");
    body.metadata = metaTransport.remaining;
  }

  const topRefs = collectSourceRefs(input);
  const topFrames = collectFrameURLs(input);
  const firstFrame = topFrames.firstFrame || metaTransport?.firstFrame || "";
  const lastFrame = topFrames.lastFrame || metaTransport?.lastFrame || "";

  const allImages = [];
  if (firstFrame) allImages.push(firstFrame);
  appendUnique(allImages, topRefs.reference_images);
  if (metaTransport) appendUnique(allImages, metaTransport.reference_images);
  if (lastFrame && !allImages.includes(lastFrame)) allImages.push(lastFrame);

  const allVideos = [];
  appendUnique(allVideos, topRefs.reference_videos);
  if (metaTransport) appendUnique(allVideos, metaTransport.reference_videos);

  const allAudios = [];
  appendUnique(allAudios, topRefs.reference_audios);
  if (metaTransport) appendUnique(allAudios, metaTransport.reference_audios);

  if (allImages.length > 30) throw new Error("Invalid or too many references in reference_images");
  if (allVideos.length > 10) throw new Error("Invalid or too many references in reference_videos");
  if (allAudios.length > 10) throw new Error("Invalid or too many references in reference_audios");

  if (allImages.length) body.reference_images = allImages;
  if (allVideos.length) body.reference_videos = allVideos;
  if (allAudios.length) body.reference_audios = allAudios;
  // Manju accepts inline images only. The host expands these opaque multipart refs
  // when serializing JSON; audio and video need public or pre-uploaded URLs.
  for (const file of files || []) {
    if (file.field !== files[0].field) throw new Error("Use the same field for all uploaded reference images");
    if (!["input_reference", "image_refs", "reference_images"].includes(file.field) || !/^image\/(png|jpeg|webp)$/i.test(file.mimeType))
      throw new Error("Use PNG, JPEG or WebP files for images and uploaded URLs for video or audio");
    if (!(file.size > 0 && file.size <= IMAGE_BYTES)) throw new Error("Image must be nonempty and at most 15 MB");
    if (!body.reference_images) body.reference_images = [];
    if (body.reference_images.length >= 30) throw new Error("At most 30 reference images are allowed");
    body.reference_images.push({ __fileRef: file.ref, encoding: "dataUrl", mimeType: file.mimeType, maxBytes: IMAGE_BYTES });
  }
  return body;
}

function videosURL(ctx) {
  const root = (ctx.baseUrl || meta.baseUrl).replace(/\/+$/, "");
  return root.endsWith("/v1") ? root + "/videos" : root + "/v1/videos";
}

function authHeaders(ctx) {
  if (typeof ctx.apiKey !== "string" || !ctx.apiKey.trim()) throw new Error("Manju channel API key is required");
  return { Authorization: "Bearer " + ctx.apiKey, Accept: "application/json" };
}

export function buildSubmitRequest(ctx) {
  return {
    url: videosURL(ctx), method: "POST", noRetry: true,
    headers: { ...authHeaders(ctx), "Content-Type": "application/json" },
    body: videoRequest(ctx, ctx.requestBody, ctx.files),
  };
}

export function extractUsage(ctx) {
  if (ctx.usagePurpose === "billing_ratios") return {};
  const body = videoRequest(ctx, ctx.requestBody, ctx.files);
  return {
    count: 1, seconds: body.seconds, resolution: body.resolution.toUpperCase(),
    input_images: body.reference_images?.length || 0,
    input_videos: body.reference_videos?.length || 0,
    input_audios: body.reference_audios?.length || 0,
    input_video_seconds: 0,
  };
}

export function extractUsageOnComplete(ctx, result, data) {
  if (result?.status !== "SUCCESS" || !isObject(data)) return null;
  // Only override the frozen submit facts with bounded provider measurements,
  // and never lower concrete submitted seconds on upstream duration bugs.
  const facts = { count: 1 };
  const seconds = [data.usage?.seconds, data.seconds, data.duration].find(validSeconds);
  const submitted = ctx?.state?.submittedSeconds;
  if (seconds !== undefined) {
    facts.seconds = validSeconds(submitted) ? Math.max(seconds, submitted) : seconds;
  }
  const input = [data.usage?.reference_video_seconds, data.usage?.input_video_seconds, data.usage?.input_seconds]
    .find((n) => Number.isFinite(n) && n >= 0 && n <= 3600);
  if (input !== undefined) facts.input_video_seconds = input;
  return facts;
}

const TASK_ID = /^[A-Za-z0-9_-]{1,200}$/;
function taskRequest(ctx, id) {
  if (typeof id !== "string" || !TASK_ID.test(id)) throw new Error("Invalid Manju task ID");
  return { url: videosURL(ctx) + "/" + id, method: "GET", headers: authHeaders(ctx) };
}

export function buildQueryRequest(ctx) {
  return taskRequest(ctx, ctx.taskId);
}

function failureReason(body) {
  const message = body?.error?.message || body?.message;
  return typeof message === "string" && message.trim() ? message.trim().slice(0, 512) : "Manju video generation failed";
}

function validMediaURL(value) {
  return typeof value === "string" && value.length <= 8192 && /^https:\/\/[a-z0-9][a-z0-9.-]*(?::443)?\/[^\s\\#]+$/i.test(value);
}

// The retrieve renderer only sees the stored snapshot. Once its signed URL has
// expired, direct clients to the gateway endpoint that obtains a fresh one.
function playbackURL(url, fallback) {
  const expiry = /[?&]exp=(\d+)(?:&|$)/.exec(url);
  return expiry && Number(expiry[1]) <= utils.unixNow() ? fallback : url;
}

export function parseTaskResult(ctx, body) {
  if (!isObject(body) || (body.object !== undefined && body.object !== "video") || (ctx.taskId && body.id && body.id !== ctx.taskId))
    return { status: "UNKNOWN" };
  switch (body.status) {
    case "queued":
    case "in_progress": {
      const result = { status: body.status === "queued" ? "QUEUED" : "IN_PROGRESS" };
      if (Number.isInteger(body.progress) && body.progress >= 0 && body.progress < 100) result.progress = body.progress + "%";
      return result;
    }
    case "completed":
      return validMediaURL(body.url) ? { status: "SUCCESS", progress: "100%" } : { status: "UNKNOWN" };
    case "failed":
    case "cancelled":
    case "canceled":
    case "expired":
      return { status: "FAILURE", reason: failureReason(body) };
    default:
      return { status: "UNKNOWN" };
  }
}

export function parseSubmitResponse(ctx, response) {
  const body = response?.body;
  if (!isObject(body) || !Number.isInteger(response.statusCode) || response.statusCode < 200 || response.statusCode >= 300 || (body.error && body.status !== "failed"))
    throw new Error(failureReason(body));
  if (typeof body.id !== "string" || !TASK_ID.test(body.id)) throw new Error("Manju did not return a valid task ID");
  const result = parseTaskResult(ctx, body);
  if (result.status === "UNKNOWN") throw new Error("Invalid Manju submission status or result");
  let submittedSeconds;
  if (isObject(ctx?.requestBody)) {
    try {
      const u = extractUsage(ctx);
      if (validSeconds(u?.seconds)) submittedSeconds = u.seconds;
    } catch {}
  }
  const parsed = {
    taskId: body.id,
    taskData: body,
    ...(submittedSeconds !== undefined ? { state: { submittedSeconds } } : {}),
  };
  if (result.status === "SUCCESS" || result.status === "FAILURE") parsed.immediate = result;
  return parsed;
}

export function listArtifacts(task) {
  if (task.status !== "SUCCESS") return [];
  const items = [{ key: "video", type: "video", mimeType: "video/mp4" }];
  if (validMediaURL(task.data?.poster_url)) items.push({ key: "poster", type: "image", mimeType: "image/jpeg" });
  return items;
}

export function buildContentRequest(ctx) {
  if (ctx.artifactKey !== "video" && ctx.artifactKey !== "poster") throw new Error("artifact_not_found");
  // Signed links expire after 15–20 minutes. Re-query the task for a fresh link
  // instead of forwarding the channel's credentials to the media origin.
  const response = utils.fetch(taskRequest(ctx, ctx.upstreamTaskId));
  if (response.status === 404 || response.status === 410) throw new Error("artifact_not_found");
  if (response.status !== 200 || response.body?.status !== "completed" || (response.body.id && response.body.id !== ctx.upstreamTaskId))
    throw new Error("Could not refresh Manju media link");
  const url = ctx.artifactKey === "video" ? response.body.url : response.body.poster_url;
  if (!validMediaURL(url)) throw new Error("artifact_not_found");
  return { url, method: "GET", credentialless: true };
}

export const protocols = {
  openai_video: {
    decodeRequest(ctx) {
      if (ctx.stream) throw new Error("Manju video generation is asynchronous");
      const multipart = ctx.body?.kind === "multipart";
      if (!multipart && ctx.body?.kind !== "json") throw new Error("JSON or multipart body required");
      const input = multipart ? multipartFields(ctx.body.fields || {}) : ctx.body.value;
      const body = videoRequest(ctx, input, multipart ? ctx.body.files : []);
      const action = REFERENCES.some(({ field }) => body[field]) ? "reference_to_video" : "text_to_video";
      // Keep the original fields only. The host passes file refs separately to both driver hooks.
      return { kind: "submit", model: ctx.model, action, requestBody: input };
    },
    render(_ctx, task) {
      const data = task.data || {};
      const output = { object: "video" };
      if (isObject(data.metadata)) output.metadata = data.metadata;
      if (task.status === "FAILURE") output.error = { code: "video_generation_failed", message: failureReason(data) };
      if (task.status === "SUCCESS") {
        const id = encodeURIComponent(task.task_id);
        output.content_url = "/v1/videos/" + id + "/content";
        if (validMediaURL(data.url)) output.url = playbackURL(data.url, output.content_url);
        if (validMediaURL(data.poster_url)) output.poster_url = playbackURL(data.poster_url, "/v1/tasks/" + id + "/artifacts/poster/content");
      }
      return output;
    },
  },
};
