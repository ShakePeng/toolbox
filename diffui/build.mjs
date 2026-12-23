import {build} from 'esbuild'
import {copyFile} from 'node:fs/promises'
const base='node_modules/monaco-editor/'
const opts={bundle:true,minify:true,write:false,format:'iife',legalComments:'inline'}
const worker=await build({...opts,entryPoints:[base+'esm/vs/editor/editor.worker.js']})
await build({...opts,write:true,entryPoints:['vendor.js'],outfile:'web/monaco.js',loader:{'.ttf':'dataurl'},define:{WORKER_CODE:JSON.stringify(worker.outputFiles[0].text)}})
for(const file of ['LICENSE','ThirdPartyNotices.txt']) await copyFile(base+file,'web/'+file)
