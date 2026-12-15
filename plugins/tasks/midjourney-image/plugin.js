// OpenAI Images -> Midjourney Proxy. Imagine produces a 2x2 grid; U1-U4 and V1-V4 act on an origin task.
export const meta = {
  apiVersion: 1,
  key: "midjourney-image",
  name: "Midjourney Imagine",
  icon: "Midjourney",
  description: {
    en: "Midjourney Imagine, Upscale, and Variation via the OpenAI Images API",
    zh: "通过 OpenAI 图片接口调用原生 Midjourney 生图、放大和变体",
  },
  version: "1.0.0",
  author: { name: "new-api contributors" },
  models: [],
  modelRouting: "channel",
  modelDiscovery: { protocol: "openai", path: "/v1/models" },
  protocols: ["openai_image"],
  fetchMode: "per_task",
  requiredCapabilities: ["task-submit-no-retry@1"],
  usageSchema: {
    image_count: { type: "number", unit: "count", unitLabel: { en: "image", zh: "张" }, description: { en: "Image generation unit price", zh: "图片生成单价" } },
  },
  usageExamples: [{ label: "Imagine", facts: { image_count: 1 } }],
};

function endpoint(ctx) {
  const base = String(ctx.baseUrl || "").replace(/\/+$/, "").replace(/\/v1$/, "");
  if (!/^https?:\/\/[^/?#@\s]+(?:\/[^?#\s]*)?$/.test(base)) throw new Error("Midjourney requires an HTTP(S) channel base URL");
  return base.endsWith("/mj") ? base : base + "/mj";
}

function headers(ctx) {
  return { "mj-api-secret": ctx.apiKey, Accept: "application/json", "Content-Type": "application/json" };
}

function modelAction(name) {
  if (typeof name !== "string") return null;
  const normalized = name.trim().toLowerCase();
  if (normalized === "mj_upscale") return "UPSCALE";
  if (normalized === "mj_variation") return "VARIATION";
  return null;
}

function normalizeAction(value) {
  if (typeof value !== "string") throw new Error("Midjourney change requires action (UPSCALE or VARIATION)");
  const normalized = value.trim().toUpperCase();
  if (normalized === "UPSCALE" || normalized === "VARIATION") return normalized;
  throw new Error("Unsupported Midjourney action: " + normalized);
}

function parseIndex(value) {
  let num = value;
  if (typeof value === "string" && /^[1-4]$/.test(value.trim())) num = Number(value.trim());
  if (typeof num !== "number" || !Number.isInteger(num) || num < 1 || num > 4) {
    throw new Error("Midjourney change requires an integer index between 1 and 4");
  }
  return num;
}

function parseOriginTaskId(value) {
  if (typeof value !== "string") throw new Error("Midjourney change requires task_id");
  const trimmed = value.trim();
  if (!trimmed || trimmed.length > 128 || /[\s\u0000-\u001f\u007f]/.test(trimmed)) {
    throw new Error("Invalid Midjourney origin task_id");
  }
  return trimmed;
}

function validateCommonOptions(request) {
  if (!request || typeof request !== "object" || Array.isArray(request)) throw new Error("Expected an image request");
  if (request.n !== undefined && request.n !== 1 && request.n !== "1") throw new Error("One Midjourney task produces one result; use n=1");
  if (request.stream && request.stream !== "false") throw new Error("Midjourney does not support streaming");
  if (request.mask !== undefined) throw new Error("Midjourney does not support mask editing");
}

function validateImagine(request) {
  validateCommonOptions(request);
  if (typeof request.prompt !== "string" || !request.prompt.trim()) throw new Error("Midjourney requires a prompt");
}

function validateChange(request) {
  const mjAction = normalizeAction(request && request.mjAction);
  if (request && request.estimateOnly === true) return { mjAction, estimateOnly: true };
  return {
    mjAction,
    originTaskId: parseOriginTaskId(request && request.originTaskId),
    index: parseIndex(request && request.index),
    estimateOnly: false,
  };
}

function findActionButton(originData, mjAction, index) {
  if (!originData || typeof originData !== "object" || !Array.isArray(originData.buttons)) return null;
  const labelTarget = (mjAction === "UPSCALE" ? "U" : "V") + index;
  const tokenPattern = mjAction === "UPSCALE"
    ? new RegExp("::upsample::" + index + "(?:::|$)", "i")
    : new RegExp("::variation::" + index + "(?:::|$)", "i");
  for (const button of originData.buttons) {
    if (!button || typeof button !== "object") continue;
    const customId = typeof button.customId === "string" ? button.customId.trim() : "";
    if (!customId) continue;
    const label = typeof button.label === "string" ? button.label.trim().toUpperCase() : "";
    if (tokenPattern.test(customId) || label === labelTarget) return customId;
  }
  return null;
}

function decode(ctx) {
  const body = ctx.body;
  const images = [];
  let request;
  if (body.kind === "json" && body.value && !Array.isArray(body.value) && typeof body.value === "object") {
    request = body.value;
    for (const key of ["image", "images", "base64Array"]) {
      if (request[key] === undefined) continue;
      const values = Array.isArray(request[key]) ? request[key] : [request[key]];
      for (const image of values) {
        if (typeof image !== "string" || !image.trim()) throw new Error("Invalid Imagine reference image");
        images.push(image);
      }
    }
  } else if (body.kind === "multipart" || body.kind === "form") {
    request = {};
    for (const key of ["prompt", "n", "stream", "mask", "task_id", "index", "action"]) {
      const values = (body.fields || {})[key];
      if (!values) continue;
      if (values.length !== 1) throw new Error(key + " must be provided once");
      request[key] = values[0];
    }
    for (const file of body.files || []) {
      if (!/^image(\[\d*\])?$/.test(file.field)) throw new Error("Imagine requires image references");
      images.push({ __fileRef: file.ref, encoding: "dataUrl" });
    }
  } else throw new Error("Expected an image request");

  validateCommonOptions(request);

  const inferredAction = modelAction(ctx.upstreamModel) || modelAction(ctx.model);
  const hasChangeFields =
    request.task_id !== undefined ||
    request.index !== undefined ||
    request.action !== undefined;
  if (inferredAction || hasChangeFields) {
    const explicitAction = request.action !== undefined ? normalizeAction(request.action) : null;
    if (inferredAction && explicitAction && inferredAction !== explicitAction) {
      throw new Error("Action does not match Midjourney model");
    }
    const mjAction = inferredAction || explicitAction;
    if (!mjAction) throw new Error("Midjourney change requires action (UPSCALE or VARIATION)");
    if (ctx.operation === "edit" || images.length > 0) {
      throw new Error("Midjourney upscale and variation do not accept reference images");
    }
    const actionName = mjAction === "UPSCALE" ? "image_upscale" : "image_variation";
    if (ctx.operation === "create" && request.task_id === undefined && request.index === undefined) {
      return {
        kind: "submit",
        model: ctx.model,
        action: actionName,
        requestBody: { mjAction, estimateOnly: true },
      };
    }
    const originTaskId = parseOriginTaskId(request.task_id);
    const index = parseIndex(request.index);
    return {
      kind: "submit",
      model: ctx.model,
      action: actionName,
      originTaskIds: [originTaskId],
      requestBody: { mjAction, originTaskId, index },
    };
  }

  validateImagine(request);
  if (ctx.operation === "edit" && !images.length) throw new Error("An image reference is required");
  const urls = images.filter(image => typeof image === "string" && /^https?:\/\/\S+$/i.test(image));
  const payload = { prompt: urls.concat([request.prompt]).join(" ") };
  const inline = images.filter(image => !urls.includes(image));
  if (inline.length) payload.base64Array = inline;
  return { kind: "submit", model: ctx.model, action: "image_generation", requestBody: payload };
}

export function buildSubmitRequest(ctx) {
  const request = ctx.requestBody;
  const model = ctx.upstreamModel || ctx.model;
  if (!model) throw new Error("Missing Midjourney model");
  const upstreamAction = modelAction(model);

  if (request && typeof request === "object" && request.mjAction !== undefined) {
    if (request.estimateOnly) throw new Error("Estimate request cannot be submitted");
    const { mjAction, originTaskId, index } = validateChange(request);
    if (upstreamAction && upstreamAction !== mjAction) {
      throw new Error("Action does not match Midjourney upstream model");
    }
    if (model.trim().toLowerCase() === "mj_imagine") {
      throw new Error("mj_imagine does not support Midjourney upscale or variation");
    }
    const origins = Array.isArray(ctx.originTasks) ? ctx.originTasks : [];
    const origin = origins.find(item => item && item.taskId === originTaskId);
    if (!origin || typeof origin.upstreamTaskId !== "string" || !origin.upstreamTaskId.trim()) {
      throw new Error("Origin Midjourney task not found");
    }
    if (origin.status !== "SUCCESS") {
      throw new Error("Origin Midjourney task is not completed");
    }
    if (origin.data && typeof origin.data === "object" && String(origin.data.action || "").trim().toUpperCase() === "UPSCALE") {
      throw new Error("Origin Midjourney task is already an upscaled single image");
    }
    const customId = findActionButton(origin.data, mjAction, index);
    if (customId) {
      return {
        method: "POST",
        url: endpoint(ctx) + "/submit/action",
        headers: headers(ctx),
        body: { taskId: origin.upstreamTaskId, customId },
        noRetry: true,
      };
    }
    return {
      method: "POST",
      url: endpoint(ctx) + "/submit/change",
      headers: headers(ctx),
      body: { taskId: origin.upstreamTaskId, action: mjAction, index },
      noRetry: true,
    };
  }

  if (upstreamAction) {
    throw new Error("Model " + model + " requires task_id and index for Midjourney " + upstreamAction);
  }
  validateImagine(request);
  const body = { model, prompt: request.prompt };
  if (request.base64Array) body.base64Array = request.base64Array;
  return { method: "POST", url: endpoint(ctx) + "/submit/imagine", headers: headers(ctx), body, noRetry: true };
}

export function parseSubmitResponse(_ctx, response) {
  const body = response.body;
  if (!body || typeof body !== "object" || Array.isArray(body)) throw new Error("Expected an MJ JSON response from /mj/submit");
  if (![1, 21, 22].includes(Number(body.code))) throw new Error(body.description || "Midjourney submission rejected");
  if (typeof body.result !== "string" || !body.result.trim() || /^\.{1,2}$/.test(body.result.trim())) throw new Error("Missing or invalid MJ task ID");
  return { taskId: body.result.trim(), taskData: { code: body.code } };
}

export function buildQueryRequest(ctx) {
  return { method: "GET", url: endpoint(ctx) + "/task/" + encodeURIComponent(ctx.taskId) + "/fetch", headers: headers(ctx) };
}

function imageURL(data) {
  if (!data || typeof data.imageUrl !== "string" || !/^https?:\/\/[^/\s?#@]+(?:[/?][^\s]*)?$/i.test(data.imageUrl))
    throw new Error("Midjourney completed without a valid image URL");
  return data.imageUrl;
}

export function parseTaskResult(ctx, body, response) {
  if (response && response.status >= 400) throw new Error("MJ task query HTTP " + response.status);
  if (!body || typeof body !== "object") throw new Error("Invalid MJ task response");
  if (body.id && String(body.id) !== ctx.taskId) throw new Error("Mismatched MJ task ID");
  const status = body.status;
  if (status === "SUCCESS") return { status, url: imageURL(body), progress: "100%" };
  if (status === "FAILURE" || status === "FAILED" || status === "CANCEL") return { status: "FAILURE", reason: body.failReason || body.description || "Midjourney task failed" };
  if (status === "NOT_START" || status === "SUBMITTED" || status === "QUEUED") return { status: "QUEUED" };
  if (status !== "IN_PROGRESS") return { status: "UNKNOWN", reason: "Unrecognized MJ task status" };
  const result = { status };
  if (/^\d{1,2}%$/.test(body.progress)) result.progress = body.progress;
  return result;
}

export function extractUsage(ctx) {
  if (ctx.requestBody && typeof ctx.requestBody === "object" && ctx.requestBody.mjAction !== undefined) {
    validateChange(ctx.requestBody);
  } else {
    validateImagine(ctx.requestBody);
  }
  return ctx.usagePurpose === "billing_ratios" ? {} : { image_count: 1 };
}

export function extractUsageOnComplete(_ctx, result) {
  return result && result.status === "SUCCESS" && result.url ? { image_count: 1 } : null;
}

export const protocols = {
  openai_image: {
    decodeRequest: decode,
    render: function (_ctx, task) {
      const response = { data: [{ url: imageURL(task.data) }] };
      if (typeof task.task_id === "string" && task.task_id.trim()) {
        response.task_id = task.task_id.trim();
      }
      if (task.data && typeof task.data.action === "string" && task.data.action.trim()) {
        response.midjourney_action = task.data.action.trim().toUpperCase();
      }
      return response;
    },
  },
};
