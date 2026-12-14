import http from 'node:http'
import https from 'node:https'
import { spawn } from 'node:child_process'
import { readFileSync } from 'node:fs'

const socketPath = '/home/node/.codex/model.sock'
const options = req => ({ socketPath, method: req.method, path: req.url, headers: req.headers })

const tls = {
  key: readFileSync('/codex-proxy/key.pem'),
  cert: readFileSync('/codex-proxy/server.pem'),
}
const server = https.createServer(tls, (req, res) => {
  const forwarded = http.request(options(req), upstream => {
    res.writeHead(upstream.statusCode, upstream.headers)
    upstream.pipe(res)
  })
  forwarded.on('error', () => res.writeHead(502).end())
  req.pipe(forwarded)
})

server.on('upgrade', (req, socket, requestHead) => {
  const forwarded = http.request(options(req))
  forwarded.on('upgrade', (upstream, tunnel, responseHead) => {
    const headers = []
    for (let i = 0; i < upstream.rawHeaders.length; i += 2) {
      headers.push(upstream.rawHeaders[i] + ': ' + upstream.rawHeaders[i + 1])
    }
    socket.write('HTTP/1.1 101 Switching Protocols\r\n' + headers.join('\r\n') + '\r\n\r\n')
    if (requestHead.length) tunnel.write(requestHead)
    if (responseHead.length) socket.write(responseHead)
    tunnel.on('error', () => socket.destroy())
    socket.on('error', () => tunnel.destroy())
    socket.pipe(tunnel).pipe(socket)
  })
  forwarded.on('response', response => {
    response.resume()
    socket.end('HTTP/1.1 ' + response.statusCode + ' Upstream Rejected Upgrade\r\nConnection: close\r\n\r\n')
  })
  forwarded.on('error', () => socket.destroy())
  forwarded.end()
})

server.on('error', () => process.exit(2))
server.listen(24680, '127.0.0.1', () => {
  const child = spawn('codex', process.argv.slice(2), { stdio: 'inherit' })
  child.on('error', () => process.exit(2))
  child.on('exit', code => process.exit(code ?? 1))
})
