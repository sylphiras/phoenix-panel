// The file editor page, laid out like Pterodactyl's: the path above, a full
// height code editor, and the language picker with the save button below.
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useLocation, useNavigate } from 'react-router'
import { CodeEditor } from '../../components/code/CodeEditor'
import { languageFor, languages } from '../../components/code/languages'
import { Button, ErrorText, Field, Input, Loading, Modal, Select } from '../../components/ui'
import { qs, useAction } from '../../lib/api'
import { requestRaw } from '../../lib/http'
import { useServer } from './context'
import { basename, Breadcrumbs, dirname, join } from './fileShared'

export function FileEdit({ isNew = false }: { isNew?: boolean }) {
  const { t } = useTranslation('server')
  const { base, can, server } = useServer()
  const location = useLocation()
  const navigate = useNavigate()
  const filesBase = `/server/${server.identifier}/files`
  // Like Pterodactyl, the path follows a "#": edit#/plugins/config.yml, new#/plugins.
  const target = decodeURIComponent(location.hash.replace(/^#/, '')) || '/'
  const path = isNew ? '' : target
  const dir = isNew ? target : dirname(target)

  const [content, setContent] = useState<string>()
  const [loadError, setLoadError] = useState<string>()
  const [loadedFor, setLoadedFor] = useState<string>()
  const [value, setValue] = useState('')
  const [lang, setLang] = useState(() => languageFor(path).id)
  const [dirty, setDirty] = useState(false)
  const [saved, setSaved] = useState(false)
  const [naming, setNaming] = useState(false)
  const a = useAction()
  const canWrite = isNew ? can('file.create') : can('file.update')

  const key = `${isNew}:${target}`
  if (loadedFor !== key) {
    setLoadedFor(key)
    setContent(isNew ? '' : undefined)
    setValue('')
    setLoadError(undefined)
    setDirty(false)
    setSaved(false)
    setLang(languageFor(path).id)
  }

  useEffect(() => {
    if (isNew) return
    let live = true
    requestRaw('GET', `${base}/files/contents${qs({ file: path })}`).then(
      (c) => live && (setContent(c), setValue(c)),
      (e: Error) => live && setLoadError(e.message),
    )
    return () => {
      live = false
    }
  }, [base, path, isNew])

  // Warn before leaving the page with unsaved changes.
  useEffect(() => {
    if (!dirty) return
    const onUnload = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', onUnload)
    return () => window.removeEventListener('beforeunload', onUnload)
  }, [dirty])

  const write = (file: string) =>
    a.run(async () => {
      await requestRaw('POST', `${base}/files/write${qs({ file })}`, value)
      setDirty(false)
      setSaved(true)
    })
  const save = () => {
    if (!canWrite || a.busy) return
    if (isNew) setNaming(true)
    else void write(path)
  }
  const create = async (name: string) => {
    const file = join(dir, name)
    if (await write(file)) {
      setNaming(false)
      navigate(`${filesBase}/edit#${encodeURI(file)}`, { replace: true })
    }
  }

  return (
    <div className="flex flex-col gap-3 md:gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Breadcrumbs dir={dir} file={isNew ? undefined : basename(path)} filesBase={filesBase} />
        <span className="text-xs text-zinc-500" aria-live="polite">
          {dirty ? t('files.editor.unsaved') : saved ? t('files.editor.saved') : ''}
        </span>
      </div>
      {loadError ? (
        <ErrorText>{loadError}</ErrorText>
      ) : content === undefined ? (
        <Loading />
      ) : (
        <div className="h-[calc(100dvh-19rem-env(safe-area-inset-bottom))] theme-scope dark min-h-80 overflow-hidden rounded-xl border border-tint/[0.06] bg-ink-950 text-zinc-200 md:h-[calc(100dvh-17rem)]">
          <CodeEditor
            key={key}
            className="h-full"
            initial={content}
            language={lang}
            readOnly={!canWrite}
            label={isNew ? t('files.newFile') : basename(path)}
            onChange={(v) => (setValue(v), setDirty(true), setSaved(false))}
            onSave={save}
          />
        </div>
      )}
      <ErrorText>{naming ? undefined : a.error}</ErrorText>
      <div className="flex items-center justify-end gap-2 max-md:sticky max-md:bottom-[calc(4.5rem+env(safe-area-inset-bottom))] max-md:z-10 max-md:rounded-xl max-md:bg-ink-900/90 max-md:p-2 max-md:backdrop-blur-xl">
        <label className="flex min-w-0 items-center gap-2 max-md:flex-1 md:w-52">
          <span className="sr-only">{t('files.editor.language')}</span>
          <Select value={lang} onChange={(e) => setLang(e.target.value)}>
            {languages.map((l) => (
              <option key={l.id} value={l.id}>
                {l.name}
              </option>
            ))}
          </Select>
        </label>
        {canWrite && (
          <Button variant="primary" busy={a.busy && !naming} disabled={content === undefined} onClick={save} className="shrink-0">
            {isNew ? t('files.editor.create') : t('files.editor.save')}
          </Button>
        )}
      </div>
      <NewFileModal open={naming} dir={dir} error={a.error} busy={a.busy} onClose={() => setNaming(false)} onSubmit={(name) => void create(name)} />
    </div>
  )
}

function NewFileModal({ open, dir, error, busy, onClose, onSubmit }: { open: boolean; dir: string; error?: string; busy: boolean; onClose: () => void; onSubmit: (name: string) => void }) {
  const { t } = useTranslation('server')
  const [name, setName] = useState('')
  return (
    <Modal open={open} title={t('files.editor.createTitle')} onClose={onClose}>
      <form
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (name.trim()) onSubmit(name.trim())
        }}
      >
        <Field label={t('files.editor.fileName')} hint={<span className="font-mono">{join(dir, name || '…')}</span>}>
          <Input autoFocus value={name} onChange={(e) => setName(e.target.value)} placeholder="config.yml" autoCapitalize="off" autoCorrect="off" spellCheck={false} />
        </Field>
        <ErrorText>{error}</ErrorText>
        <div className="flex justify-end">
          <Button type="submit" variant="primary" busy={busy} disabled={!name.trim()}>
            {t('files.editor.create')}
          </Button>
        </div>
      </form>
    </Modal>
  )
}

export function FileNew() {
  return <FileEdit isNew />
}

