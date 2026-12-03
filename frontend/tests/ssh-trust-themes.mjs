// Isolated rendering check: no Wails runtime, keyring, profile data or real SSH.
// CHROME_BIN may point to a local Chromium executable.
import {execFileSync} from 'node:child_process'
import {mkdtempSync,writeFileSync,readdirSync,readFileSync} from 'node:fs'
import {tmpdir} from 'node:os'
import {join,resolve} from 'node:path'
import {pathToFileURL} from 'node:url'
import assert from 'node:assert/strict'
import {build} from 'vite'
import vue from '@vitejs/plugin-vue'
import tailwind from '@tailwindcss/vite'

const dir=mkdtempSync(join(tmpdir(),'tobiro-trust-ui-'))
const chrome=process.env.CHROME_BIN || '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'
const result=await build({configFile:false,plugins:[{
  name:'isolated-host-review',enforce:'pre',
  resolveId(id){if(id===resolve('theme-check')||id==='theme-check')return '\0theme-check';if(id===resolve('src/api')||id==='@/api')return '\0@/api';if(id===resolve('src/stores/sessions')||id==='@/stores/sessions')return '\0@/stores/sessions'},
  load(id){
    if(id==='\0@/api')return 'export function ReplaceHostKey(){ throw new Error("offline fixture") }'
    if(id==='\0@/stores/sessions')return 'export const useSessionsStore=()=>({hostKeyRequest:window.fixture})'
    if(id==='\0theme-check')return `
      import {createApp,h,nextTick} from 'vue'
      import Unknown from '@/components/HostKeyDialog.vue'
      import Changed from '@/components/HostKeyChangedDialog.vue'
      const [theme,kind]=location.hash.slice(1).split(':')
      document.documentElement.dataset.theme=theme
      window.fixture={host:'fixture.example:2222',algorithm:'ssh-ed25519',fingerprint:'SHA256:fixture',knownHosts:'fixture/known_hosts'}
      createApp({render:()=>kind==='unknown'?h(Unknown):h(Changed,{change:window.fixture})}).mount('#app')
      nextTick(()=>{
        const dialog=document.querySelector('[role=dialog]')
        const text=dialog.innerText
        if(!['fixture.example:2222','SHA256:fixture','ssh-ed25519',kind==='unknown'?'man-in-the-middle':'connection was refused'].every(s=>text.includes(s)))return
        if(dialog.getBoundingClientRect().width<100)return
        document.body.dataset.verified=getComputedStyle(dialog).backgroundColor
      })`
  }
},vue(),tailwind()],resolve:{alias:{'@':resolve('src')}},
build:{write:false,rollupOptions:{input:'theme-check',output:{format:'iife',inlineDynamicImports:true}}}})
const outputs=(Array.isArray(result)?result[0]:result).output
const html=join(dir,'fixture.html')
const css=readdirSync('dist/assets').filter(p=>p.endsWith('.css')).map(p=>readFileSync(join('dist/assets',p),'utf8')).join('\n')
writeFileSync(html,`<!doctype html><meta charset="utf-8"><style>${css}</style><div id="app"></div><script>${outputs.find(x=>x.type==='chunk').code.replace(/<\/script/gi,'<\\/script')}</script>`)
for(const kind of ['unknown','changed']){
  const colors=[]
  for(const theme of ['light','dark']){
    const dom=execFileSync(chrome,['--headless','--disable-gpu','--disable-background-networking','--no-first-run',`--user-data-dir=${dir}/browser`,'--dump-dom',`${pathToFileURL(html)}#${theme}:${kind}`],{encoding:'utf8',timeout:20000,maxBuffer:4<<20,stdio:['ignore','pipe','pipe']})
    const background=dom.match(/<body data-verified="([^"]+)"/)?.[1]
    assert.ok(background && background!=='rgba(0, 0, 0, 0)',`${kind}/${theme}: missing rendered dialog or theme background`)
    colors.push(background)
    console.log(`PASS ${kind}/${theme}: ${background}`)
  }
  assert.notEqual(colors[0],colors[1],'the host review must follow the selected theme')
}
