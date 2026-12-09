import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router'
import { Button, Card, ConfirmButton, Empty, ErrorText, Field, Input, Loading, Modal, Table, Td, Textarea } from '../../components/ui'
import { api, qs, useAction, useQuery, type Item, type List } from '../../lib/api'
import { bytes, relative } from '../../lib/format'
import { requestRaw, upload as postForm } from '../../lib/http'
import { useServer } from './context'

interface FileObject {
  name: string
  mode: string
  size: number
  is_file: boolean
  is_symlink: boolean
  mimetype: string
  modified_at: string
}

const archive = /\.(zip|tar|tar\.gz|tgz|gz|rar|7z|tar\.bz2|tbz2|tar\.xz|txz)$/i

function editable(f: FileObject) {
  return f.is_file && !/^(application\/(jar|octet-stream|zip|gzip|x-gzip|x-tar)|inode\/directory|image\/(?!svg))/.test(f.mimetype)
}

function join(dir: string, name: string) {
  return `${dir.replace(/\/+$/, '')}/${name}`.replace(/^\/*/, '/')
}

export function Files() {
  const { t } = useTranslation('server')
  const { base, can } = useServer()
  const [params, setParams] = useSearchParams()
  const dir = params.get('dir') || '/'
  const q = useQuery<List<FileObject>>(`${base}/files/list${qs({ directory: dir })}`)
  const [selected, setSelected] = useState<string[]>([])
  const [editing, setEditing] = useState<{ path: string; content: string; isNew: boolean }>()
  const [folder, setFolder] = useState(false)
  const [renaming, setRenaming] = useState<string>()
  const action = useAction()
  const upload = useRef<HTMLInputElement>(null)

  const files = (q.data?.data.map((d) => d.attributes) ?? []).sort((a, b) =>
    a.is_file === b.is_file ? a.name.localeCompare(b.name) : a.is_file ? 1 : -1,
  )
  const open = (d: string) => {
    setSelected([])
    setParams(d === '/' ? {} : { dir: d })
  }
  const crumbs = dir.split('/').filter(Boolean)
  const refresh = async () => {
    setSelected([])
    await q.reload()
  }

  const edit = (f: FileObject) =>
    action.run(async () => {
      const path = join(dir, f.name)
      const content = await requestRaw('GET', `${base}/files/contents${qs({ file: path })}`)
      setEditing({ path, content, isNew: false })
    })
  const download = (f: FileObject) =>
    action.run(async () => {
      const r = await api.get<Item<{ url: string }>>(`${base}/files/download${qs({ file: join(dir, f.name) })}`)
      window.location.assign(r.attributes.url)
    })
  const uploadFiles = (list: FileList | null) =>
    list &&
    action.run(async () => {
      const r = await api.get<Item<{ url: string; scan?: boolean }>>(`${base}/files/upload`)
      const form = new FormData()
      for (const f of Array.from(list)) form.append('files', f)
      // Phoenix: with malware scanning on, the panel scans the files and
      // forwards clean ones to the node; its errors name what was found.
      if (r.attributes.scan) {
        await postForm(`${base}/files/upload${qs({ directory: dir })}`, form)
        await refresh()
        return
      }
      const res = await fetch(`${r.attributes.url}&directory=${encodeURIComponent(dir)}`, { method: 'POST', body: form })
      if (!res.ok) throw new Error(t('files.uploadFailed'))
      await refresh()
    })

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <nav className="flex flex-wrap items-center gap-1 font-mono text-sm text-zinc-400">
          <button type="button" className="hover:text-white" onClick={() => open('/')}>
            /home/container
          </button>
          {crumbs.map((c, i) => (
            <span key={i} className="flex items-center gap-1">
              <span className="text-zinc-600">/</span>
              <button type="button" className="hover:text-white" onClick={() => open(`/${crumbs.slice(0, i + 1).join('/')}`)}>
                {c}
              </button>
            </span>
          ))}
        </nav>
        {can('file.create') && (
          <div className="flex gap-2">
            <Button size="sm" onClick={() => setFolder(true)}>
              {t('files.newFolder')}
            </Button>
            <Button size="sm" onClick={() => setEditing({ path: '', content: '', isNew: true })}>
              {t('files.newFile')}
            </Button>
            <Button size="sm" variant="primary" onClick={() => upload.current?.click()} busy={action.busy}>
              {t('files.upload')}
            </Button>
            <input ref={upload} type="file" multiple hidden onChange={(e) => void uploadFiles(e.target.files)} />
          </div>
        )}
      </div>
      <ErrorText>{action.error ?? q.error?.message}</ErrorText>
      {selected.length > 0 && (
        <div className="glass flex items-center justify-between rounded-xl px-4 py-2 text-sm">
          <span>{t('files.selected', { count: selected.length })}</span>
          <div className="flex gap-2">
            {can('file.archive') && (
              <Button
                size="sm"
                onClick={() => action.run(async () => (await api.post(`${base}/files/compress`, { root: dir, files: selected }), await refresh()))}
              >
                {t('files.compress')}
              </Button>
            )}
            {can('file.delete') && (
              <ConfirmButton
                label={t('files.delete')}
                title={t('files.deleteTitle')}
                body={t('files.deleteBody', { count: selected.length })}
                onConfirm={async () => (await api.post(`${base}/files/delete`, { root: dir, files: selected }), await refresh())}
              />
            )}
          </div>
        </div>
      )}
      <Card>
        {q.loading && !q.data ? (
          <Loading />
        ) : files.length === 0 ? (
          <Empty title={t('files.empty')} />
        ) : (
          <Table head={['', t('files.name'), t('files.size'), t('files.modified'), '']}>
            {dir !== '/' && (
              <tr className="hover:bg-white/[0.02]">
                <Td />
                <Td>
                  <button type="button" className="text-zinc-400 hover:text-white" onClick={() => open(dir.split('/').slice(0, -1).join('/') || '/')}>
                    ..
                  </button>
                </Td>
                <Td />
                <Td />
                <Td />
              </tr>
            )}
            {files.map((f) => (
              <tr key={f.name} className="hover:bg-white/[0.02]">
                <Td className="w-8">
                  <input
                    type="checkbox"
                    className="accent-ember-500"
                    checked={selected.includes(f.name)}
                    onChange={(e) => setSelected((s) => (e.target.checked ? [...s, f.name] : s.filter((x) => x !== f.name)))}
                  />
                </Td>
                <Td>
                  <button
                    type="button"
                    className="flex items-center gap-2 text-start text-zinc-200 hover:text-ember-400"
                    onClick={() => (f.is_file ? editable(f) && can('file.read-content') && void edit(f) : open(join(dir, f.name)))}
                  >
                    <span className="text-zinc-500">{f.is_file ? '📄' : '📁'}</span>
                    {f.name}
                  </button>
                </Td>
                <Td className="text-zinc-400 tabular-nums">{f.is_file ? bytes(f.size) : ''}</Td>
                <Td className="text-zinc-500">{relative(f.modified_at)}</Td>
                <Td className="text-end whitespace-nowrap">
                  <div className="flex justify-end gap-1">
                    {f.is_file && can('file.read-content') && (
                      <Button size="sm" variant="ghost" onClick={() => void download(f)}>
                        {t('files.download')}
                      </Button>
                    )}
                    {f.is_file && archive.test(f.name) && can('file.archive') && (
                      <Button
                        size="sm"
                        variant="ghost"
                        onClick={() => action.run(async () => (await api.post(`${base}/files/decompress`, { root: dir, file: f.name }), await refresh()))}
                      >
                        {t('files.unarchive')}
                      </Button>
                    )}
                    {can('file.update') && (
                      <Button size="sm" variant="ghost" onClick={() => setRenaming(f.name)}>
                        {t('files.rename')}
                      </Button>
                    )}
                  </div>
                </Td>
              </tr>
            ))}
          </Table>
        )}
      </Card>
      <Editor base={base} dir={dir} state={editing} onClose={() => setEditing(undefined)} onSaved={refresh} canWrite={can('file.update') || can('file.create')} />
      <NameModal
        open={folder}
        title={t('files.newFolder')}
        initial=""
        onClose={() => setFolder(false)}
        onSubmit={async (name) => (await api.post(`${base}/files/create-folder`, { root: dir, name }), await refresh())}
      />
      <NameModal
        open={renaming !== undefined}
        title={t('files.rename')}
        initial={renaming ?? ''}
        onClose={() => setRenaming(undefined)}
        onSubmit={async (name) => (await api.put(`${base}/files/rename`, { root: dir, files: [{ from: renaming, to: name }] }), await refresh())}
      />
    </div>
  )
}

function NameModal({ open, title, initial, onClose, onSubmit }: { open: boolean; title: string; initial: string; onClose: () => void; onSubmit: (v: string) => Promise<unknown> }) {
  const { t } = useTranslation('server')
  const [value, setValue] = useState(initial)
  const a = useAction()
  return (
    <Modal open={open} title={title} onClose={onClose}>
      <form
        key={initial + String(open)}
        className="space-y-4"
        onSubmit={async (e) => {
          e.preventDefault()
          if (await a.run(() => onSubmit(value))) onClose()
        }}
      >
        <Field label={t('files.name')}>
          <Input autoFocus defaultValue={initial} onChange={(e) => setValue(e.target.value)} />
        </Field>
        <ErrorText>{a.error}</ErrorText>
        <div className="flex justify-end">
          <Button type="submit" variant="primary" busy={a.busy}>
            {t('ui.save', { ns: 'common' })}
          </Button>
        </div>
      </form>
    </Modal>
  )
}

function Editor({
  base,
  dir,
  state,
  onClose,
  onSaved,
  canWrite,
}: {
  base: string
  dir: string
  state?: { path: string; content: string; isNew: boolean }
  onClose: () => void
  onSaved: () => Promise<void>
  canWrite: boolean
}) {
  const { t } = useTranslation('server')
  const [content, setContent] = useState('')
  const [name, setName] = useState('')
  const [loadedFor, setLoadedFor] = useState<typeof state>()
  const a = useAction()
  if (state !== loadedFor) {
    setLoadedFor(state)
    setContent(state?.content ?? '')
    setName('')
  }
  if (!state) return null
  const save = () =>
    a.run(async () => {
      const path = state.isNew ? join(dir, name) : state.path
      await requestRaw('POST', `${base}/files/write${qs({ file: path })}`, content)
      await onSaved()
      onClose()
    })
  return (
    <Modal open title={state.isNew ? t('files.newFile') : state.path} onClose={onClose} wide>
      <div className="space-y-4">
        {state.isNew && (
          <Field label={t('files.name')}>
            <Input autoFocus value={name} onChange={(e) => setName(e.target.value)} />
          </Field>
        )}
        <Textarea
          value={content}
          onChange={(e) => setContent(e.target.value)}
          spellCheck={false}
          rows={22}
          className="font-mono text-xs leading-relaxed"
          onKeyDown={(e) => {
            if ((e.ctrlKey || e.metaKey) && e.key === 's') {
              e.preventDefault()
              void save()
            }
          }}
        />
        <ErrorText>{a.error}</ErrorText>
        {canWrite && (
          <div className="flex justify-end">
            <Button variant="primary" busy={a.busy} disabled={state.isNew && !name} onClick={() => void save()}>
              {t('ui.save', { ns: 'common' })}
            </Button>
          </div>
        )}
      </div>
    </Modal>
  )
}
