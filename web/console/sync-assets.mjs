import { readFile, writeFile, readdir } from 'node:fs/promises'

const html = new URL('../index.html', import.meta.url)
const dir = new URL('../vendor/console/', import.meta.url)
const files = await readdir(dir)
const js = files.find(name => /^console-.*\.js$/.test(name))
const css = files.find(name => /^console-.*\.css$/.test(name))
if (!js || !css) throw new Error('控制台资源构建不完整')

const source = await readFile(html, 'utf8')
const marker = /<!-- console:assets -->[\s\S]*?<!-- console:end -->/
if (!marker.test(source)) throw new Error('未找到控制台资源占位')

const eol = source.includes('\r\n') ? '\r\n' : '\n'
const tags = [
  '<!-- console:assets -->',
  '<link rel="stylesheet" href="/vendor/console/' + css + '">',
  '<script type="module" src="/vendor/console/' + js + '"></script>',
  '<!-- console:end -->',
].join(eol + '    ')

await writeFile(html, source.replace(marker, tags))

// 归集核心开源依赖许可证，随嵌入产物一同留档
const licenses = []
const pkgList = [
  'react',
  'react-dom',
  'scheduler',
  'three',
  'kubai-icons-react',
  'lucide-react',
  'sonner',
  'cmdk',
  'misans',
  '@radix-ui/react-alert-dialog',
  '@radix-ui/react-dialog',
  '@radix-ui/react-dropdown-menu',
  '@radix-ui/react-select',
  '@radix-ui/react-switch',
  '@radix-ui/react-tabs',
  '@radix-ui/react-tooltip',
]
for (const name of pkgList) {
  try {
    const pkg = new URL('./node_modules/' + name + '/', import.meta.url)
    const file = (await readdir(pkg)).find(n => /^license(\.txt|\.md)?$/i.test(n))
    if (file) {
      licenses.push(name + '\n' + await readFile(new URL(file, pkg), 'utf8'))
    }
  } catch {
    // 忽略可选子依赖
  }
}
await writeFile(new URL('LICENSES.txt', dir), licenses.join('\n\n'))
