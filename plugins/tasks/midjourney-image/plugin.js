// OpenAI Images -> Midjourney Proxy. A grid is one image and one native task.
export const meta = {
  apiVersion: 1,
  key: "midjourney-image",
  name: "Midjourney Imagine",
  icon: "Midjourney",
  description: { en: "Midjourney Imagine through the OpenAI Images API", zh: "通过 OpenAI 图片接口调用原生 Midjourney Imagine 任务" },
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

function validate(request) {
  if (!request || typeof request.prompt !== "string" || !request.prompt.trim()) throw new Error("Midjourney requires a prompt");
  if (request.n !== undefined && request.n !== 1 && request.n !== "1") throw new Error("One Imagine task produces one image grid; use n=1");
  if (request.stream && request.stream !== "false") throw new Error("Imagine does not support streaming");
  if (request.mask !== undefined) throw new Error("Imagine does not support mask editing");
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
    for (const key of ["prompt", "n", "stream", "mask"]) {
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
  validate(request);
  if (ctx.operation === "edit" && !images.length) throw new Error("An image reference is required");
  const urls = images.filter(image => typeof image === "string" && /^https?:\/\/\S+$/i.test(image));
  const payload = { prompt: urls.concat([request.prompt]).join(" ") };
  const inline = images.filter(image => !urls.includes(image));
  if (inline.length) payload.base64Array = inline;
  return { kind: "submit", model: ctx.model, action: "image_generation", requestBody: payload };
}

export function buildSubmitRequest(ctx) {
  const request = ctx.requestBody;
  validate(request);
  const model = ctx.upstreamModel || ctx.model;
  if (!model) throw new Error("Missing Imagine model");
  const body = { model, prompt: request.prompt };
  if (request.base64Array) body.base64Array = request.base64Array;
  return { method: "POST", url: endpoint(ctx) + "/submit/imagine", headers: headers(ctx), body, noRetry: true };
}

export function parseSubmitResponse(_ctx, response) {
  const body = response.body;
  if (!body || typeof body !== "object" || Array.isArray(body)) throw new Error("Expected an MJ JSON response from /mj/submit/imagine");
  if (![1, 21, 22].includes(Number(body.code))) throw new Error(body.description || "Imagine submission rejected");
  if (typeof body.result !== "string" || !body.result.trim() || /^\.{1,2}$/.test(body.result.trim())) throw new Error("Missing or invalid MJ task ID");
  return { taskId: body.result.trim(), taskData: { code: body.code } };
}

export function buildQueryRequest(ctx) {
  return { method: "GET", url: endpoint(ctx) + "/task/" + encodeURIComponent(ctx.taskId) + "/fetch", headers: headers(ctx) };
}

function imageURL(data) {
  if (!data || typeof data.imageUrl !== "string" || !/^https?:\/\/[^/\s?#@]+(?:[/?][^\s]*)?$/i.test(data.imageUrl))
    throw new Error("Imagine completed without a valid image URL");
  return data.imageUrl;
}

export function parseTaskResult(ctx, body, response) {
  if (response && response.status >= 400) throw new Error("MJ task query HTTP " + response.status);
  if (!body || typeof body !== "object") throw new Error("Invalid MJ task response");
  if (body.id && String(body.id) !== ctx.taskId) throw new Error("Mismatched MJ task ID");
  const status = body.status;
  if (status === "SUCCESS") return { status, url: imageURL(body), progress: "100%" };
  if (status === "FAILURE" || status === "FAILED" || status === "CANCEL") return { status: "FAILURE", reason: body.failReason || body.description || "Imagine failed" };
  if (status === "NOT_START" || status === "SUBMITTED" || status === "QUEUED") return { status: "QUEUED" };
  if (status !== "IN_PROGRESS") return { status: "UNKNOWN", reason: "Unrecognized MJ task status" };
  const result = { status };
  if (/^\d{1,2}%$/.test(body.progress)) result.progress = body.progress;
  return result;
}

export function extractUsage(ctx) {
  validate(ctx.requestBody);
  return ctx.usagePurpose === "billing_ratios" ? {} : { image_count: 1 };
}

export function extractUsageOnComplete(_ctx, result) {
  return result && result.status === "SUCCESS" && result.url ? { image_count: 1 } : null;
}

export const protocols = {
  openai_image: {
    decodeRequest: decode,
    render: function (_ctx, task) { return { data: [{ url: imageURL(task.data) }] }; },
  },
};
