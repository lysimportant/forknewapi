// Manju Seedance 2.5: https://manju.my/docs/#m-seedance-2-5
const MODEL = "seedance-2.5";
const RATIOS = ["16:9", "9:16", "1:1", "4:3", "3:4", "21:9"];
const RESOLUTIONS = ["480P", "720P", "768P", "1080P", "2K", "4K"];
const IMAGE_BYTES = 15 * 1024 * 1024;
const REFERENCES = [
  { field: "reference_images", aliases: ["input_reference", "image_refs"], max: 30 },
  { field: "reference_videos", aliases: ["video_refs"], max: 10 },
  { field: "reference_audios", aliases: ["audio_refs"], max: 10 },
];

export const meta = {
  apiVersion: 1,
  key: "manju",
  name: "Manju Seedance 2.5",
  description: { en: "Manju video generation from text, images, video and audio", zh: "Manju 文生视频与图像、视频、音频参考生成" },
  version: "1.0.0",
  author: { name: "new-api contributors" },
  baseUrl: "https://manju.my",
  models: [MODEL],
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
  // These are pricing tiers, not a claim that the generation endpoint accepts all six.
  usageExamples: RESOLUTIONS.map((resolution) => ({
    label: resolution,
    facts: { count: 1, seconds: 5, resolution, input_images: 0, input_videos: 0, input_audios: 0, input_video_seconds: 0 },
  })),
};

function isObject(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function validSeconds(value) {
  return Number.isInteger(value) && value >= 4 && value <= 30;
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

// Build the wire body and the billing facts from the same validated input. Metadata is
// opaque customer data on Manju, never an override for duration or reference usage.
function videoRequest(input, files) {
  if (!isObject(input)) throw new Error("Video request must be a JSON object");
  if (input.callback_url !== undefined) throw new Error("Manju does not support callback_url");
  const prompt = typeof input.prompt === "string" ? input.prompt.trim() : "";
  if (prompt.length > 8000) throw new Error("Prompt must contain 5 to 4000 characters");
  const length = Array.from(prompt).length;
  if (length < 5 || length > 4000) throw new Error("Prompt must contain 5 to 4000 characters");
  if (input.seconds !== undefined && input.duration !== undefined && String(input.seconds) !== String(input.duration))
    throw new Error("Conflicting seconds and duration");
  let seconds = input.seconds === undefined ? input.duration : input.seconds;
  if (seconds === undefined) seconds = 5;
  if (typeof seconds === "string" && /^\d{1,2}$/.test(seconds)) seconds = Number(seconds);
  if (!validSeconds(seconds)) throw new Error("Video duration must be an integer from 4 to 30 seconds");

  if (input.resolution !== undefined && !["720p", "720P"].includes(input.resolution))
    throw new Error("Manju Seedance 2.5 supports only 720p");
  let ratio = input.ratio === undefined ? input.aspect_ratio : input.ratio;
  if (input.size !== undefined && !["720p", "720P"].includes(input.size)) {
    const match = typeof input.size === "string" && /^(\d{3,4})x(\d{3,4})$/i.exec(input.size);
    if (!match || Math.min(Number(match[1]), Number(match[2])) !== 720) throw new Error("Unsupported 720p video size");
    const sizeRatio = RATIOS.find((item) => {
      const [w, h] = item.split(":");
      return Number(match[1]) * Number(h) === Number(match[2]) * Number(w);
    });
    if (!sizeRatio || (ratio !== undefined && sizeRatio !== ratio)) throw new Error("Invalid size or conflicting ratio");
    ratio = sizeRatio;
  }
  if (ratio === undefined) ratio = "16:9";
  if (!RATIOS.includes(ratio) || (input.aspect_ratio !== undefined && input.aspect_ratio !== ratio)) throw new Error("Invalid or conflicting video ratio");
  const body = { model: MODEL, prompt, seconds, ratio, resolution: "720p" };
  if (input.metadata !== undefined) {
    if (!isObject(input.metadata)) throw new Error("Metadata must be a JSON object");
    const json = JSON.stringify(input.metadata);
    if (json.length > 2048 || encodeURIComponent(json).replace(/%../g, "x").length > 2048) throw new Error("Metadata exceeds 2048 bytes");
    if (json.includes('"__fileRef":')) throw new Error("Reserved file reference in metadata");
    body.metadata = input.metadata;
  }

  for (const { field, aliases, max } of REFERENCES) {
    const names = [field, ...aliases].filter((name) => input[name] !== undefined);
    if (!names.length) continue;
    if (names.length > 1) throw new Error("Provide only one spelling of " + field);
    let refs = input[names[0]];
    if (names[0] === "input_reference" && typeof refs === "string") refs = [refs];
    if (!Array.isArray(refs) || refs.length > max || refs.some((ref) => !validReference(ref, field === "reference_images")))
      throw new Error("Invalid or too many references in " + field);
    if (refs.length) body[field] = refs.slice();
  }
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

function submission(ctx) {
  if (String(ctx.upstreamModel || ctx.model || ctx.requestBody?.model).toLowerCase() !== MODEL) throw new Error("Unsupported Manju model");
  return videoRequest(ctx.requestBody, ctx.files);
}

export function buildSubmitRequest(ctx) {
  return {
    url: videosURL(ctx), method: "POST", noRetry: true,
    headers: { ...authHeaders(ctx), "Content-Type": "application/json" },
    body: submission(ctx),
  };
}

export function extractUsage(ctx) {
  if (ctx.usagePurpose === "billing_ratios") return {};
  const body = submission(ctx);
  return {
    count: 1, seconds: body.seconds, resolution: body.resolution.toUpperCase(),
    input_images: body.reference_images?.length || 0,
    input_videos: body.reference_videos?.length || 0,
    input_audios: body.reference_audios?.length || 0,
    input_video_seconds: 0,
  };
}

export function extractUsageOnComplete(_ctx, result, data) {
  if (result?.status !== "SUCCESS" || !isObject(data)) return null;
  // Only override the frozen submit facts with bounded provider measurements.
  const facts = { count: 1 };
  const seconds = [data.usage?.seconds, data.seconds, data.duration].find(validSeconds);
  if (seconds !== undefined) facts.seconds = seconds;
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
  const parsed = { taskId: body.id, taskData: body };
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
      if (String(ctx.upstreamModel || ctx.model).toLowerCase() !== MODEL) throw new Error("Unsupported Manju model");
      const multipart = ctx.body?.kind === "multipart";
      if (!multipart && ctx.body?.kind !== "json") throw new Error("JSON or multipart body required");
      const input = multipart ? multipartFields(ctx.body.fields || {}) : ctx.body.value;
      const body = videoRequest(input, multipart ? ctx.body.files : []);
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
