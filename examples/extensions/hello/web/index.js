// Hello Phoenix: an example extension in plain JavaScript (no build step).
// Phoenix calls the default export once with its SDK and uses what it
// returns. See docs/extensions.md for every slot and SDK helper.
export default function hello(phoenix) {
  const { React, ui, api, hooks, router, extension } = phoenix
  const h = React.createElement
  const { banner, tone } = extension.settings

  // Slot: above the server list.
  function Banner() {
    const { user } = hooks.useUser()
    if (!banner) return null
    return h('div', { className: `hello-banner hello-banner--${tone}` }, user ? `${banner} (${user.username})` : banner)
  }

  // Slot: next to the power buttons. Slot props carry the server.
  function UptimePill({ server }) {
    return h('span', { className: 'hello-pill' }, `${server.node} · ${server.identifier}`)
  }

  // A page in the sidebar, at /ext/hello.
  function DashboardPage() {
    const q = api.useQuery('/api/client/account')
    return h(
      'div',
      { className: 'mx-auto max-w-3xl space-y-6' },
      h(ui.PageHeader, { title: 'Hello Phoenix', subtitle: 'A page added by an extension.' }),
      h(
        ui.Card,
        { title: 'Your account' },
        q.data ? h('p', { className: 'text-sm text-zinc-300' }, `Signed in as ${q.data.attributes.email}.`) : h(ui.Loading),
      ),
    )
  }

  // A tab on every server, at /server/<id>/ext/hello.
  function ServerPage() {
    const { server } = hooks.useServer()
    return h(ui.Card, { title: 'Hello from an extension' }, h('p', { className: 'text-sm text-zinc-300' }, `This is ${server.name}.`))
  }

  // Below the settings on /admin/extensions/hello.
  function AdminPage() {
    const location = router.useLocation()
    return h(ui.Card, { title: 'Extension admin page' }, h('p', { className: 'text-sm text-zinc-400' }, `Rendered by the extension at ${location.pathname}.`))
  }

  return {
    slots: {
      'dashboard.before': Banner,
      'server.console.powerButtons': UptimePill,
    },
    routes: {
      dashboard: [{ path: '', name: 'Hello', component: DashboardPage }],
      server: [{ path: '', name: 'Hello', component: ServerPage }],
    },
    admin: AdminPage,
  }
}
