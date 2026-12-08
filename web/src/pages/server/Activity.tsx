import { ActivityList } from '../../components/ActivityList'
import { useServer } from './context'

export function Activity() {
  const { base } = useServer()
  return <ActivityList url={`${base}/activity`} />
}
