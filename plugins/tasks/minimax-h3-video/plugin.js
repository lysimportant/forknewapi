/** 第三方 OpenAI 视频兼容 MiniMax H3 插件；清晰度为渠道能力选项，不代表供应商保证支持。 */
export const meta = {
  apiVersion: 1,
  key: "minimax-h3-video",
  name: "MiniMax H3 (OpenAI compatible)",
  icon: "Hailuo.Color",
  description: {
    en: "Third-party OpenAI-compatible MiniMax H3 video generation, billed by seconds and model resolution. Not the native MiniMax API.",
    zh: "第三方 OpenAI 视频兼容 MiniMax H3，按秒和模型清晰度计费；不是 MiniMax 官方原生接口。",
  },
  version: "1.2.0",
  author: { name: "lysimportant/forknewapi" },
  models: [],
  modelRouting: "channel",
  modelDiscovery: { protocol: "openai", path: "/v1/models" },
  fetchMode: "per_task",
  protocols: ["openai_video", { name: "openai_responses", supports: ["stream", "sync", "background"] }],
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
    { label: "360P · 6s", facts: { count: 1, seconds: 6, resolution: "360P", input_images: 0, input_videos: 0, input_video_seconds: 0, input_audios: 0 } },
    { label: "768P · 6s", facts: { count: 1, seconds: 6, resolution: "768P", input_images: 0, input_videos: 0, input_video_seconds: 0, input_audios: 0 } },
    { label: "1080P · 6s", facts: { count: 1, seconds: 6, resolution: "1080P", input_images: 0, input_videos: 0, input_video_seconds: 0, input_audios: 0 } },
    { label: "2K · 6s", facts: { count: 1, seconds: 6, resolution: "2K", input_images: 0, input_videos: 0, input_video_seconds: 0, input_audios: 0 } },
  ],
};

const MAX_INPUT_MEDIA = 128;
const MAX_SECONDS = 3600;

function isPlainObject(v) {
  return Boolean(v) && typeof v === "object" && !Array.isArray(v);
}

function isReferenceMedia(item) {
  if (item === undefined || item === null || item === "") return false;
  if (!isPlainObject(item)) return true;
  return !["first_frame", "last_frame", "control", "control_audio", "audio_control"].includes(String(item.role || "").trim().toLowerCase());
}

function extractMediaUrl(item, nestedKey) {
  if (typeof item === "string") return item.trim();
  if (!isPlainObject(item)) return "";
  if (nestedKey && isPlainObject(item[nestedKey]) && typeof item[nestedKey].url === "string") {
    return item[nestedKey].url.trim();
  }
  if (nestedKey && typeof item[nestedKey] === "string") return item[nestedKey].trim();
  if (typeof item.url === "string") return item.url.trim();
  return "";
}

function referenceDuration(item) {
  if (!isPlainObject(item)) return 0;
  const raw = item.duration_seconds !== undefined ? item.duration_seconds : (item.durationSeconds !== undefined ? item.durationSeconds : item.duration);
  if (raw === undefined || raw === null) return 0;
  const seconds = Number(raw);
  if (!Number.isFinite(seconds) || seconds < 0 || seconds > MAX_SECONDS) {
    throw new Error("Invalid reference video duration");
  }
  return seconds;
}

function normalizeMediaRequest(req) {
  const out = Object.assign({}, req);
  if (out.metadata === undefined || out.metadata === null) return out;
  let metaObj = out.metadata;
  if (typeof metaObj === "string") {
    const trimmed = metaObj.trim();
    if (!trimmed) {
      delete out.metadata;
      return out;
    }
    metaObj = JSON.parse(trimmed);
  }
  if (!isPlainObject(metaObj)) return out;
  const metaCopy = Object.assign({}, metaObj);
  if (Array.isArray(metaCopy.content)) {
    const extraImages = [];
    const extraVideos = [];
    const extraAudios = [];
    for (const item of metaCopy.content) {
      if (!isPlainObject(item)) continue;
      const role = typeof item.role === "string" ? item.role.trim().toLowerCase() : "";
      if (item.type === "image_url") {
        const url = extractMediaUrl(item, "image_url");
        if (!url) continue;
        if (role === "first_frame" && !out.first_frame) {
          out.first_frame = url;
        } else if (role === "last_frame" && !out.last_frame) {
          out.last_frame = url;
        } else if (role === "first_frame" || role === "last_frame" || role === "control") {
          extraImages.push({ url, role });
        } else {
          extraImages.push(url);
        }
      } else if (item.type === "video_url") {
        const url = extractMediaUrl(item, "video_url");
        if (!url) continue;
        const vidObj = isPlainObject(item.video_url) ? item.video_url : {};
        const dur = vidObj.duration_seconds !== undefined ? vidObj.duration_seconds :
          (vidObj.durationSeconds !== undefined ? vidObj.durationSeconds :
            (vidObj.duration !== undefined ? vidObj.duration :
              (item.duration_seconds !== undefined ? item.duration_seconds :
                (item.durationSeconds !== undefined ? item.durationSeconds : item.duration))));
        if (dur !== undefined && dur !== null) {
          const entry = { url, duration_seconds: dur };
          if (role && role !== "reference_video") entry.role = role;
          extraVideos.push(entry);
        } else if (role && role !== "reference_video") {
          extraVideos.push({ url, role });
        } else {
          extraVideos.push(url);
        }
      } else if (item.type === "audio_url") {
        const url = extractMediaUrl(item, "audio_url");
        if (!url) continue;
        extraAudios.push(["control", "control_audio", "audio_control"].includes(role) ? { url, role } : url);
      }
    }
    if (extraImages.length > 0) {
      out.reference_images = (Array.isArray(out.reference_images) ? out.reference_images : []).concat(extraImages);
    }
    if (extraVideos.length > 0) {
      out.reference_videos = (Array.isArray(out.reference_videos) ? out.reference_videos : []).concat(extraVideos);
    }
    if (extraAudios.length > 0) {
      out.reference_audios = (Array.isArray(out.reference_audios) ? out.reference_audios : []).concat(extraAudios);
    }
    delete metaCopy.content;
  }
  if (metaCopy.omni_reference_task_type !== undefined) delete metaCopy.omni_reference_task_type;
  const metaRatio = typeof metaCopy.ratio === "string" && metaCopy.ratio.trim()
    ? metaCopy.ratio.trim()
    : (typeof metaCopy.aspect_ratio === "string" && metaCopy.aspect_ratio.trim() ? metaCopy.aspect_ratio.trim() : "");
  if (metaRatio && !out.aspect_ratio && !out.ratio && metaRatio.toLowerCase() !== "adaptive") {
    out.aspect_ratio = metaRatio;
  }
  delete metaCopy.ratio;
  delete metaCopy.aspect_ratio;
  if (Object.keys(metaCopy).length === 0) {
    delete out.metadata;
  } else {
    out.metadata = metaCopy;
  }
  return out;
}

function countRefMedia(req, files) {
  let inputImages = (files || []).length;
  let inputVideos = 0;
  let inputAudios = 0;
  let inputVideoSeconds = 0;

  for (const key of ["input_reference", "image", "image_url", "reference_image"]) {
    if (isReferenceMedia(req[key])) inputImages += 1;
  }
  for (const key of ["reference_images", "images", "image_urls", "referenceImages"]) {
    if (Array.isArray(req[key])) inputImages += req[key].filter(isReferenceMedia).length;
  }
  if (isReferenceMedia(req.video)) {
    inputVideos += 1;
    inputVideoSeconds += referenceDuration(req.video);
  }
  for (const key of ["reference_videos", "videos", "referenceVideos"]) {
    if (!Array.isArray(req[key])) continue;
    for (const item of req[key]) {
      if (!isReferenceMedia(item)) continue;
      inputVideos += 1;
      inputVideoSeconds += referenceDuration(item);
    }
  }
  if (isReferenceMedia(req.audio)) inputAudios += 1;
  for (const key of ["reference_audios", "audios", "referenceAudios"]) {
    if (Array.isArray(req[key])) inputAudios += req[key].filter(isReferenceMedia).length;
  }
  if (inputVideoSeconds > MAX_SECONDS) throw new Error("Total reference video duration exceeds host limit");
  return {
    input_images: Math.min(inputImages, MAX_INPUT_MEDIA),
    input_videos: Math.min(inputVideos, MAX_INPUT_MEDIA),
    input_video_seconds: inputVideoSeconds,
    input_audios: Math.min(inputAudios, MAX_INPUT_MEDIA),
  };
}

function inferAction(req, files) {
  for (const key of [
    "reference_images", "images", "image_urls", "referenceImages",
    "reference_videos", "videos", "referenceVideos",
    "reference_audios", "audios", "referenceAudios",
  ]) {
    if (Array.isArray(req[key]) && req[key].length > 0) return "reference_to_video";
  }
  if (req.video || req.audio) return "reference_to_video";
  if (req.input_reference || req.image || req.image_url || req.reference_image || req.first_frame || req.last_frame || (files || []).length) {
    return "image_to_video";
  }
  return "text_to_video";
}

/** 规范化根地址或 /v1 地址；不改变供应商自定义路径前缀。 */
function apiBase(ctx) {
  const base = String(ctx.baseUrl || "").replace(/\/+$/, "");
  if (!/^https?:\/\/[^/?#]+(?:\/[^?#]*)?$/.test(base)) throw new Error("channel base URL must be an HTTP(S) API base without query or fragment");
  return /\/v1$/.test(base) ? base : base + "/v1";
}

/** 校验共享生成参数，保留显式值；3600 秒只是宿主安全上限，供应商可有更严格限制。 */
function validateRequest(req, model) {
  if (!req || typeof req !== "object" || Array.isArray(req)) throw new Error("request body must be an object");
  if (typeof req.prompt !== "string" || !req.prompt.trim()) throw new Error("prompt is required");
  if (req.seconds === undefined && req.duration === undefined) throw new Error("seconds or duration is required for per-second billing");
  for (const key of ["seconds", "duration"]) {
    if (req[key] !== undefined) {
      const value = req[key];
      if (
        (typeof value !== "string" && typeof value !== "number") ||
        String(value).trim() === "" ||
        !Number.isFinite(Number(value)) ||
        Number(value) <= 0 ||
        Number(value) > 3600
      )
        throw new Error(key + " must be greater than 0 and at most 3600");
    }
  }
  if (req.seconds !== undefined && req.duration !== undefined && Number(req.seconds) !== Number(req.duration)) throw new Error("seconds and duration conflict");
  for (const key of ["n", "count", "batch_size"]) {
    if (req[key] !== undefined && ![1, "1"].includes(req[key])) throw new Error("only one video per request is supported");
  }
  // 计费参数只接受顶层值，防止透传对象另带时长、批量或清晰度绕过预扣校验。
  for (const container of ["metadata", "parameters"]) {
    if (req[container] === undefined) continue;
    let extra = req[container];
    if (typeof extra === "string") extra = JSON.parse(extra);
    if (!extra || typeof extra !== "object" || Array.isArray(extra)) throw new Error(container + " must be a JSON object");
    for (const key of ["seconds", "duration", "resolution", "size", "n", "count", "batch_size"]) {
      if (Object.prototype.hasOwnProperty.call(extra, key))
        throw new Error(container + "." + key + " is not supported; provide billing parameters at the top level");
    }
  }
  resolutionFact(req, model);
}

/** 从模型后缀确定计费清晰度；校验显式参数，避免模型档位与价格事实不一致。 */
function resolutionFact(req, model) {
  const resolutions = { "minimax_h3-1080p": "1080P", "minimax_h3-2K": "2K", "minimax_h3-768p": "768P" };
  const modelName = model || req.model;
  if (typeof modelName !== "string" || !modelName.trim()) throw new Error("model is required");
  // 新 ID 只从显式清晰度推导计费事实，未提供时不猜档位。
  let expected = Object.prototype.hasOwnProperty.call(resolutions, modelName) ? resolutions[modelName] : undefined;
  for (const key of ["resolution", "size"]) {
    if (req[key] === undefined) continue;
    if (typeof req[key] !== "string") throw new Error(key + " must be a resolution label or pixel dimensions");
    const value = req[key].toUpperCase();
    let actual = value;
    if (!meta.usageSchema.resolution.enum.includes(value)) {
      const dimensions = /^(\d{1,4})X(\d{1,4})$/.exec(value);
      const shortSide = dimensions ? Math.min(Number(dimensions[1]), Number(dimensions[2])) : 0;
      actual = { 360: "360P", 480: "480P", 720: "720P", 768: "768P", 1080: "1080P", 1440: "2K", 2160: "4K" }[shortSide];
    }
    if (!actual) throw new Error("invalid " + key);
    if (!expected) expected = actual;
    if (actual !== expected) throw new Error(key + " conflicts with model resolution " + expected);
  }
  return expected;
}
/** 构造第三方 /videos 请求；有文件时复用宿主 multipart 文件引用，不读取本机文件。 */
export function buildSubmitRequest(ctx) {
  if (ctx.action && !["text_to_video", "image_to_video", "reference_to_video"].includes(ctx.action)) throw new Error("unsupported video action");
  const req = ctx.requestBody;
  validateRequest(req, ctx.upstreamModel || ctx.model);
  const normalized = normalizeMediaRequest(req);
  const body = Object.assign({}, normalized, { model: ctx.upstreamModel || ctx.model });
  const headers = { Authorization: "Bearer " + ctx.apiKey };
  const descriptor = { url: apiBase(ctx) + "/videos", method: "POST", headers };
  if ((ctx.files || []).length) {
    const parts = [];
    for (const key of Object.keys(body)) {
      if (body[key] !== undefined && body[key] !== null)
        parts.push({ name: key, value: typeof body[key] === "object" ? JSON.stringify(body[key]) : body[key] });
    }
    for (const file of ctx.files) {
      if (file.field !== "input_reference") throw new Error("only input_reference file is supported");
      parts.push({ name: file.field, fileRef: file.ref, filename: file.filename });
    }
    return Object.assign(descriptor, { bodyType: "multipart", parts });
  }
  headers["Content-Type"] = "application/json";
  return Object.assign(descriptor, { body });
}

/** 提取标准顶层任务 ID；不把错误响应或不明包装格式视为提交成功。 */
export function parseSubmitResponse(ctx, resp) {
  const body = resp.body || {};
  if (body.error) throw new Error("upstream rejected video creation");
  const taskId = body.id || body.task_id;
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

/** 报告已校验秒数与模型清晰度；旧倍率入口返回空对象，防止额外乘价。 */
export function extractUsage(ctx) {
  validateRequest(ctx.requestBody, ctx.upstreamModel || ctx.model);
  if (ctx.usagePurpose === "billing_ratios") return {};
  const req = normalizeMediaRequest(ctx.requestBody);
  const media = countRefMedia(req, ctx.files);
  const usage = {
    count: 1,
    seconds: Number(req.seconds === undefined ? req.duration : req.seconds),
    input_images: media.input_images,
    input_videos: media.input_videos,
    input_video_seconds: media.input_video_seconds,
    input_audios: media.input_audios,
  };
  const resolution = resolutionFact(req, ctx.upstreamModel || ctx.model);
  if (resolution) usage.resolution = resolution;
  return usage;
}

/** 成功时按上游明确提供的有效秒数结算；缺失时保留预扣秒数，模型清晰度不变，错误秒数显式报错。 */
export function extractUsageOnComplete(task, result, body) {
  if (!result || result.status !== "SUCCESS") return null;
  const response = body || {};
  if (response.seconds === undefined && response.duration === undefined) return null;
  for (const key of ["seconds", "duration"]) {
    const raw = response[key];
    if (raw === undefined) continue;
    if (
      (typeof raw !== "number" && typeof raw !== "string") ||
      String(raw).trim() === "" ||
      !Number.isFinite(Number(raw)) ||
      Number(raw) <= 0 ||
      Number(raw) > 3600
    )
      throw new Error("upstream " + key + " must be greater than 0 and at most 3600");
  }
  if (response.seconds !== undefined && response.duration !== undefined && Number(response.seconds) !== Number(response.duration))
    throw new Error("upstream seconds and duration conflict");
  const measured = Number(response.seconds === undefined ? response.duration : response.seconds);
  const submitted = task?.state?.submittedSeconds;
  return {
    seconds:
      typeof submitted === "number" && Number.isFinite(submitted) && submitted > 0
        ? Math.max(measured, submitted)
        : measured,
  };
}

/** 查询上游任务；路径参数编码，避免任务 ID 改写请求路径。 */
export function buildQueryRequest(ctx) {
  return { url: apiBase(ctx) + "/videos/" + encodeURIComponent(ctx.taskId), method: "GET", headers: { Authorization: "Bearer " + ctx.apiKey } };
}

/** 明确映射 OpenAI 视频状态；未知响应不能默认为处理中或成功。 */
export function parseTaskResult(_ctx, body) {
  if (!body || typeof body !== "object" || Array.isArray(body)) return { status: "UNKNOWN", reason: "invalid video response" };
  const statuses = {
    queued: "QUEUED",
    pending: "QUEUED",
    processing: "IN_PROGRESS",
    in_progress: "IN_PROGRESS",
    completed: "SUCCESS",
    failed: "FAILURE",
    cancelled: "FAILURE",
    canceled: "FAILURE",
    expired: "FAILURE",
  };
  const status = body.error ? "FAILURE" : statuses[body.status];
  if (!status) return { status: "UNKNOWN", reason: "unrecognized video status" };
  const result = { status };
  if (status === "FAILURE") {
    const raw =
      (body.error && (typeof body.error === "string" ? body.error : body.error.message || body.error.code)) ||
      body.fail_reason ||
      body.message ||
      body.reason ||
      "";
    const cleaned = String(raw)
      .replace(/https?:\/\/[^\s"'<>)\]}，。；！？、]+/gi, " ")
      .replace(/Bearer\s+\S+/gi, "Bearer [redacted]")
      .replace(/\bsk-[A-Za-z0-9_-]{4,}/g, "[redacted]")
      .replace(/\s{2,}/g, " ")
      .trim();
    result.reason = cleaned || "upstream video generation failed";
  }
  if (status === "SUCCESS") result.progress = "100%";
  else if (typeof body.progress === "number" && Number.isFinite(body.progress) && body.progress >= 0 && body.progress < 100)
    result.progress = body.progress + "%";
  return result;
}

/** 成功后声明视频制品；下载通过宿主受控代理，不向客户端暴露渠道密钥。 */
export function listArtifacts(task) {
  return task.status === "SUCCESS" ? [{ key: "video", type: "video" }] : [];
}

/** 标准接口使用鉴权 content 路径；明确返回的 CDN 地址采用无凭据下载。 */
export function buildContentRequest(ctx) {
  if (ctx.artifactKey !== "video") throw new Error("artifact_not_found");
  let data = ctx.data || {};
  if (data.data && data.data.task_id && data.data.data) data = data.data.data;
  const url = data.video_url || data.url || (data.video && data.video.url);
  if (url !== undefined) {
    if (typeof url !== "string" || !/^https?:\/\//.test(url)) throw new Error("invalid video artifact URL");
    return { url, method: ctx.clientRequest.method, credentialless: true };
  }
  return {
    url: apiBase(ctx) + "/videos/" + encodeURIComponent(ctx.upstreamTaskId) + "/content",
    method: ctx.clientRequest.method,
    headers: { Authorization: "Bearer " + ctx.apiKey },
  };
}

/** 生成宿主制品的 HTML 视频输出；地址来自宿主授权后的制品链接。 */
function videoOutput(ctx) {
  const artifact = ctx.artifacts && ctx.artifacts.video;
  if (!artifact || !artifact.url) throw new Error("video artifact is unavailable");
  const escaped = String(artifact.url).replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  return '<video controls src="' + escaped + '"></video>';
}

/** 注册 OpenAI 视频及纯文本 Responses 生成入口，沿用宿主任务状态、鉴权和结算。 */
export const protocols = {
  openai_video: {
    /** 解码 JSON 或 multipart；校验生成数量和时长，不猜测供应商默认参数。 */
    decodeRequest: function (ctx) {
      let req;
      if (ctx.body && ctx.body.kind === "json") {
        req = ctx.body.value;
      } else if (ctx.body && ctx.body.kind === "multipart") {
        req = {};
        for (const key of Object.keys(ctx.body.fields || {})) {
          const values = ctx.body.fields[key];
          if (values.length !== 1) throw new Error(key + " must be provided once");
          req[key] = values[0];
        }
        const files = ctx.body.files || [];
        if (
          files.length > 1 ||
          files.some(function (file) {
            return file.field !== "input_reference";
          })
        )
          throw new Error("only one input_reference file is supported");
      } else throw new Error("JSON or multipart body required");
      validateRequest(req, ctx.upstreamModel || ctx.model);
      const normalized = normalizeMediaRequest(req);
      return {
        kind: "submit",
        model: ctx.model,
        action: inferAction(normalized, ctx.body.files),
        requestBody: Object.assign({}, normalized, { model: ctx.model }),
      };
    },
    /** 返回标准视频任务表示；宿主负责写入最终公共状态与生命周期字段。 */
    render: function (_ctx, task) {
      const statuses = { NOT_START: "queued", SUBMITTED: "queued", QUEUED: "queued", IN_PROGRESS: "in_progress", SUCCESS: "completed", FAILURE: "failed" };
      return { id: task.task_id, object: "video", model: (task.properties || {}).origin_model_name || "", status: statuses[task.status] || "unknown" };
    },
  },
  openai_responses: {
    /** 仅接受单轮文本 input；视频专用参数显式复制，不静默丢弃工具或历史消息。 */
    decodeRequest: function (ctx) {
      const req = ctx.body && ctx.body.kind === "json" && ctx.body.value;
      if (!req || typeof req !== "object" || Array.isArray(req) || typeof req.input !== "string")
        throw new Error("video Responses requires a text input string");
      for (const key of ["tools", "tool_choice", "previous_response_id", "conversation", "instructions", "images", "image", "input_reference", "reference_images"]) {
        if (req[key] !== undefined && req[key] !== null) throw new Error("video Responses does not support " + key);
      }
      const body = { model: ctx.model, prompt: req.input };
      for (const key of ["seconds", "duration", "resolution", "size", "aspect_ratio", "n", "count", "batch_size"]) {
        if (req[key] !== undefined) body[key] = req[key];
      }
      validateRequest(body, ctx.upstreamModel || ctx.model);
      return { kind: "submit", model: ctx.model, action: "text_to_video", requestBody: body };
    },
    /** 输出进度与唯一终态；失败事件交由宿主完成标准 Responses 封装。 */
    renderEvents: function (ctx, task, previousState) {
      const status = task.status || "UNKNOWN";
      const state = { status, progress: task.progress || "" };
      if (status === "SUCCESS")
        return { events: previousState && previousState.status === status ? [] : [{ type: "output", data: videoOutput(ctx) }], state, done: true };
      if (status === "FAILURE") {
        const cleaned = String((task && task.fail_reason) || "")
          .replace(/https?:\/\/[^\s"'<>)\]}，。；！？、]+/gi, " ")
          .replace(/\s{2,}/g, " ")
          .trim();
        return { events: [{ type: "error", code: "video_generation_failed", message: cleaned || "Video generation failed" }], state, done: true };
      }
      return {
        events:
          previousState && previousState.status === status && previousState.progress === state.progress
            ? []
            : [{ type: "progress", message: status.toLowerCase() }],
        state,
        done: false,
      };
    },
    /** 返回成功的纯视频消息；不直接输出供应商地址或密钥。 */
    renderFinal: function (ctx) {
      return {
        output: [
          {
            type: "message",
            status: "completed",
            role: "assistant",
            content: [{ type: "output_text", text: videoOutput(ctx), annotations: [], logprobs: [] }],
          },
        ],
        metadata: { vendor: "minimax-h3-video" },
      };
    },
  },
};
