import { useTranslation } from 'react-i18next'
import { Webhooks } from '../../components/Webhooks'
import { useServer } from './context'

/** A server's own alert webhooks (owner and admins). */
export function Alerts() {
  const { t } = useTranslation('monitoring')
  const { base } = useServer()
  return <Webhooks endpoint={`${base}/alerts/webhooks`} hint={t('alerts.hint')} />
}
