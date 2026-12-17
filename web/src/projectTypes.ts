import type { Api } from './api/swagger/Api'
import type { Project, ProjectTab } from './console'

export type ProjectProps = {
  project: Project
  client: Api<never>
}

export type RefreshProps = ProjectProps & { onRefreshProjects: () => void }

export interface DetailProps extends RefreshProps {
  tab: ProjectTab
  onChanged: (project: Project) => void
  onDeleted: () => void
}
