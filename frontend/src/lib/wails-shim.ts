// Wails 3 桌面模式会以 HEAD 探测 /wails/custom.js（该脚本仅在 server 模式提供）。
// 不拦截时 DevTools 会显示一条无害的 404；这里直接返回 404 Response，
// 让 runtime 跳过加载，同时不产生真实网络请求。
const originalFetch = window.fetch.bind(window)

window.fetch = (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
  const url =
    typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
  const method = (init?.method ?? 'GET').toUpperCase()
  if (method === 'HEAD' && url.endsWith('/wails/custom.js')) {
    return Promise.resolve(new Response(null, { status: 404 }))
  }
  return originalFetch(input, init)
}

export {}
