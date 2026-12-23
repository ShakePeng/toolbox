const $ = id => document.getElementById(id)
const { editor, languages } = monaco
const main = document.querySelector('main')
const menu = document.querySelector('aside')
let timer
function notice(text) {
  $('notice').textContent = text
  $('notice').hidden = false
  clearTimeout(timer)
  timer = setTimeout(() => $('notice').hidden = true, 4000)
}

languages.register({id:'json'})
languages.setMonarchTokensProvider('json', {
  tokenizer:{root:[
    [/"(?:[^"\\]|\\.)*"(?=\s*:)/, 'string.key.json'],
    [/"(?:[^"\\]|\\.)*"/, 'string.value.json'],
    [/-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?/, 'number'],
    [/true|false|null/, 'keyword']
  ]}
})
editor.defineTheme('toolbox-dark', {
  base:'vs-dark', inherit:true, rules:[{token:'string.key.json',foreground:'9CDCFE'}],
  colors:{
    'editor.background':'#191d23', 'editor.lineHighlightBackground':'#ffffff06',
    'diffEditor.insertedLineBackground':'#31ba661c', 'diffEditor.removedLineBackground':'#ef57571f',
    'diffEditor.insertedTextBackground':'#35c76844', 'diffEditor.removedTextBackground':'#f333354d'
  }
})
function theme(light) {
  document.documentElement.classList.toggle('light', light)
  editor.setTheme(light ? 'vs' : 'toolbox-dark')
}
const diff = editor.createDiffEditor(main, {
  automaticLayout:true, originalEditable:true, readOnly:false,
  renderSideBySide:true, useInlineViewWhenSpaceIsLimited:false,
  renderMarginRevertIcon:false, enableSplitViewResizing:false,
  ignoreTrimWhitespace:false, renderIndicators:true, maxComputationTime:0, links:false,
  minimap:{enabled:false}, fontSize:14, lineHeight:23, fontFamily:'Menlo, Consolas, monospace',
  scrollBeyondLastLine:false, padding:{top:10}, lineNumbersMinChars:3,
  stickyScroll:{enabled:false}, quickSuggestions:false, wordBasedSuggestions:'off',
  dropIntoEditor:{enabled:false}, unicodeHighlight:{ambiguousCharacters:false,nonBasicASCII:false}
})
theme(new URLSearchParams(location.search).get('light') == 'true')
const models = [editor.createModel(''),editor.createModel('')]
const panes = [diff.getOriginalEditor(),diff.getModifiedEditor()]
const names = [$('left'),$('right')]
diff.setModel({original:models[0],modified:models[1]})
const extensions = {js:'javascript',jsx:'javascript',ts:'typescript',tsx:'typescript',go:'go',py:'python',java:'java',json:'json',css:'css',html:'html',yml:'yaml',yaml:'yaml',md:'markdown',sql:'sql',sh:'shell'}
function meta() {
  const formats = models.map(m => m.getEOL() == '\n' ? 'LF' : 'CRLF')
  const types = names.map(b => b.dataset.ext?.toUpperCase() || 'TXT')
  $('meta').textContent = ['UTF-8', ...new Set(formats), ...new Set(types)].join('　')
  $('hint').hidden = models.some(m => m.getValueLength())
}
function setFile(i, {name,text}) {
  const ext = name.split('.').pop().toLowerCase()
  names[i].querySelector('span').textContent = name || (i ? '打开右侧文件' : '打开左侧文件')
  names[i].dataset.name = name
  names[i].dataset.ext = extensions[ext] ? ext : ''
  names[i].title = name || '打开文件'
  editor.setModelLanguage(models[i],extensions[ext] || 'plaintext')
  models[i].setValue(text)
  panes[i].setScrollTop(0)
  meta()
}
let pending = 0
function install(files, side=0) {
  pending++
  files.forEach((file,i) => setFile(side+i,file))
}
async function load(list, side) {
  if (!list.length) return
  if (list.length > 2) return notice('一次最多选择两个文件')
  const id = ++pending
  try {
    const files = await Promise.all(Array.from(list,async file => {
      if (file.size > 5*1024*1024) throw Error(file.name+' 超过 5 MB')
      const bytes = await file.arrayBuffer()
      let text
      try { text = new TextDecoder('utf-8',{fatal:true}).decode(bytes) }
      catch { throw Error(file.name+' 不是 UTF-8 文本') }
      if (text.includes('\0')) throw Error(file.name+' 不是文本文件')
      return {name:file.name,text}
    }))
    if (pending == id) install(files, files.length == 2 ? 0 : side)
  } catch (err) { notice(err.message) }
}
let side = 0
names.forEach((btn,i) => btn.onclick = () => {
  side = i
  $('files').value = ''
  $('files').click()
})
$('files').onchange = e => load(e.target.files,side)
for (const type of ['dragover','drop']) {
  window.addEventListener(type,e => {
    if (!Array.from(e.dataTransfer.types).includes('Files')) return
    e.preventDefault()
    e.stopPropagation()
    document.body.classList.toggle('drag',type == 'dragover')
    if (type == 'drop') load(e.dataTransfer.files,e.clientX < innerWidth/2 ? 0 : 1)
  },true)
}
window.addEventListener('dragleave',e => {if (!e.relatedTarget) document.body.classList.remove('drag')})
let changes = [], current = -1
function count() {
  $('count').textContent = (current+1)+' / '+changes.length
  $('prev').disabled = $('next').disabled = !changes.length
}
function stats() {
  changes = diff.getLineChanges() || []
  current = -1
  let added=0, removed=0, changed=0
  for (const c of changes) {
    const left = c.originalEndLineNumber ? c.originalEndLineNumber - c.originalStartLineNumber + 1 : 0
    const right = c.modifiedEndLineNumber ? c.modifiedEndLineNumber - c.modifiedStartLineNumber + 1 : 0
    changed += Math.min(left,right)
    added += Math.max(0,right-left)
    removed += Math.max(0,left-right)
  }
  $('added').textContent = '+'+added+' 新增'
  $('removed').textContent = '−'+removed+' 删除'
  $('changed').textContent = '~'+changed+' 修改'
  count()
}
function jump(step) {
  if (!changes.length) return
  current = current < 0 ? (step > 0 ? 0 : changes.length-1) : (current+step+changes.length)%changes.length
  const c = changes[current]
  const line = Math.max(1,c.modifiedStartLineNumber)
  panes[1].setPosition({lineNumber:line,column:1})
  panes[1].revealLineInCenter(line)
  count()
}
diff.onDidUpdateDiff(stats)
models.forEach(m=>m.onDidChangeContent(meta))
stats()
meta()
$('prev').onclick = () => jump(-1)
$('next').onclick = () => jump(1)
document.addEventListener('keydown',e => {
  if (e.key == 'F7') {e.preventDefault(); e.stopPropagation(); jump(e.shiftKey ? -1 : 1)}
  if (e.key == 'Escape') menu.hidden = true
},true)
function layout(split) {
  diff.updateOptions({renderSideBySide:split})
  $('split').classList.toggle('active',split)
  $('inline').classList.toggle('active',!split)
}
$('split').onclick = () => layout(true)
$('inline').onclick = () => layout(false)
$('fold').onchange = e => diff.updateOptions({hideUnchangedRegions:{enabled:e.target.checked}})
$('spaces').onchange = e => diff.updateOptions({ignoreTrimWhitespace:e.target.checked})
$('wrap').onchange = e => diff.updateOptions({wordWrap:e.target.checked?'on':'off'})
$('swap').onclick = () => install(models.map((m,i)=>({name:names[i].dataset.name || '',text:m.getValue()})).reverse())
$('settings').onclick = () => menu.hidden = !menu.hidden
document.addEventListener('click',e => {
  if (!menu.contains(e.target) && !$('settings').contains(e.target)) menu.hidden = true
})
$('clear').onclick = () => {
  menu.hidden = true
  if (confirm('清空两侧内容？原文件不会改变。')) install([{name:'',text:''},{name:'',text:''}])
}
async function format(sort) {
  menu.hidden = true
  try {
    const versions = models.map(m => m.getVersionId())
    const texts = await Promise.all(models.map(m => window.mygo.call('DiffWindow.FormatJSON',m.getValue(),sort)))
    if (models.some((m,i) => versions[i] != m.getVersionId())) return
    models.forEach((m,i)=>{
      editor.setModelLanguage(m,'json')
      names[i].dataset.ext = 'json'
      m.pushStackElement()
      m.pushEditOperations([], [{range:m.getFullModelRange(),text:texts[i]}],()=>null)
      m.pushStackElement()
    })
    meta()
  } catch { notice('请确认两侧都是有效的 JSON') }
}
$('format').onclick = () => format(false)
$('sort').onclick = () => format(true)
$('pin').onclick = async () => {
  const pinned = !$('pin').classList.contains('active')
  try {
    await window.mygo.call('DiffWindow.Pin', pinned)
    $('pin').classList.toggle('active',pinned)
    $('pin').title = pinned ? '取消置顶' : '窗口置顶'
  } catch { notice('窗口置顶失败') }
}
if (window.mygo) {
  window.mygo.on('diff-files', files=>install(files))
  window.mygo.on('diff-light', theme)
  window.mygo.on('diff-error', notice)
}
