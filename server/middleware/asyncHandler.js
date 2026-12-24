// Express 4 不会自动把异步路由的异常交给全局错误处理中间件。
export default function asyncHandler(handler) {
  return (req, res, next) => handler(req, res, next).catch(next)
}
