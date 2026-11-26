export function redirectRuleURL(siteId: string, path: string) {
  return "/sites/" + encodeURIComponent(siteId) + "/redirect-rule?path=" + encodeURIComponent(path);
}

export class APIError extends Error {
  constructor(
    message: string,
    public status: number,
    public data?: unknown,
  ) {
    super(message);
  }
}
export async function api<T>(
  path: string,
  method = "GET",
  body?: unknown,
): Promise<T> {
  const headers: Record<string, string> = {
    "X-Requested-With": "nginx-web-ui",
  };
  const isForm = body instanceof FormData;
  if (body !== undefined && !isForm)
    headers["Content-Type"] = "application/json";
  let response: Response;
  try {
    response = await fetch("/api" + path, {
      method,
      headers,
      credentials: "same-origin",
      body:
        body === undefined ? undefined : isForm ? body : JSON.stringify(body),
    });
  } catch {
    throw new APIError("网络连接失败，请检查服务后重试", 0);
  }
  if (response.status === 401 && path !== "/auth/login")
    window.dispatchEvent(new Event("session-expired"));
  let result: {
    success: boolean;
    data: unknown;
    message?: string;
    error?: { detail?: unknown };
  };
  try {
    result = await response.json();
  } catch {
    throw new APIError("服务返回了无效响应，请检查服务日志", response.status);
  }
  if (!response.ok || !result.success) {
    const fallback: Record<number, string> = {
      400: "请求参数无效",
      401: "登录已失效，请重新登录",
      403: "请求被拒绝，请检查访问来源",
      500: "服务处理失败，请检查日志",
    };
    throw new APIError(
      result.message || fallback[response.status] || "请求失败",
      response.status,
      result.data ?? result.error?.detail,
    );
  }
  return result.data as T;
}
