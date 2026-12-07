import { run } from '@cat-hub/plugin-sdk'

run({
  start(host, signal) {
    const seconds = Number(host.config.interval) > 0 ? Number(host.config.interval) : 60
    let count = 0
    const timer = setInterval(() => {
      host.emit({ type: 'hello.tick', payload: { count: ++count } }).catch((e) => host.log('error', String(e)))
    }, seconds * 1000)
    signal.addEventListener('abort', () => clearInterval(timer))
  },
  actions: {
    greet(params, _ctx, host) {
      return { text: `${host.config.greeting || '你好'}，${params.name}！` }
    },
  },
})
