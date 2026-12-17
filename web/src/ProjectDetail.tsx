import { useTranslation } from 'react-i18next'
import { useState } from 'react'
import { Boxes, Download, HardDrive, History, KeyRound, Link2, QrCode, Settings2, Upload } from 'lucide-react'
import { Breadcrumb, BreadcrumbItem, BreadcrumbLink, BreadcrumbList, BreadcrumbPage, BreadcrumbSeparator } from '@/components/ui/breadcrumb'
import { Button } from '@/components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { fileSize, formatVersion, platformName, projectTabs } from './console'
import { AccessBadge, AppIcon, Metrics } from './ui'
import { ShareModal } from './ShareLinks'
import UploadDialog from './UploadDialog'
import { Builds } from './ProjectBuilds'
import { ProjectSettings } from './ProjectSettings'
import { Tokens } from './ProjectTokens'
import type { DetailProps } from './projectTypes'

const tabIcons = { builds: Boxes, tokens: KeyRound, settings: Settings2 }

export default function ProjectDetail({
  project,
  client,
  tab,
  onChanged,
  onDeleted,
  onRefreshProjects,
}: DetailProps) {
  const { t } = useTranslation()
  const [buildRevision, reloadBuilds] = useState(0)
  const [uploading, setUploading] = useState(false)
  const [sharingProject, setSharingProject] = useState(false)
  const target = `#projects/${project.id}`

  return (
    <div className="flex flex-col gap-5">
      <Breadcrumb aria-label={t('detail.breadcrumb')}>
        <BreadcrumbList>
          <BreadcrumbItem><BreadcrumbLink href="#projects">{t('nav.dashboard')}</BreadcrumbLink></BreadcrumbItem>
          <BreadcrumbSeparator />
          <BreadcrumbItem className="min-w-0 flex-1"><BreadcrumbPage className="truncate">{project.name}</BreadcrumbPage></BreadcrumbItem>
        </BreadcrumbList>
      </Breadcrumb>

      <div className="flex flex-col items-start justify-between gap-4 md:flex-row">
        <div className="flex min-w-0 items-start gap-4">
          <AppIcon iconUrl={project.latest_build?.icon_url} platform={project.platform} alt={project.name ?? ''} size="lg" />
          <div className="flex min-w-0 flex-col gap-1.5">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="text-2xl leading-tight font-semibold tracking-tight wrap-anywhere sm:text-3xl">{project.name}</h1>
              <AccessBadge protectedDownload={project.password_protected} />
            </div>
            <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-xs text-muted-foreground sm:text-sm">
              <span className="wrap-anywhere">
                {platformName(project.platform)} · <code className="font-mono text-xs">{project.bundle_id}</code>
              </span>
              {project.latest_build ? (
                <span className="font-medium text-foreground wrap-anywhere">
                  <span className="sr-only">{t('detail.stat.latest')} </span>
                  {formatVersion(project.latest_build.bundle_version, project.latest_build.build_number)}
                </span>
              ) : null}
              {project.project_url && project.slug ? (
                <button
                  type="button"
                  className="inline-flex min-w-0 items-center gap-1 rounded-sm font-mono text-xs text-primary hover:underline"
                  onClick={() => setSharingProject(true)}
                >
                  <Link2 className="size-3.5 shrink-0" />
                  <span className="wrap-anywhere">/p/{project.slug}</span>
                </button>
              ) : null}
            </div>
            {project.description ? (
              <p className="max-w-2xl text-sm text-muted-foreground wrap-anywhere">{project.description}</p>
            ) : null}
          </div>
        </div>
        <div className="flex shrink-0 flex-wrap items-center gap-2 max-md:w-full max-md:*:flex-1">
          {project.project_url ? (
            <Button variant="outline" type="button" onClick={() => setSharingProject(true)}>
              <QrCode data-icon="inline-start" />{t('detail.share')}
            </Button>
          ) : null}
          <Button onClick={() => setUploading(true)}><Upload data-icon="inline-start" />{t('upload.title')}</Button>
        </div>
      </div>

      <Metrics
        label={t('grid.overview')}
        items={[
          { icon: Boxes, label: t('grid.stat.builds'), value: project.build_count ?? 0 },
          { icon: Download, label: t('detail.stat.downloads'), value: project.total_downloads ?? 0 },
          { icon: HardDrive, label: t('detail.stat.size'), value: fileSize(project.total_file_size ?? 0) },
          {
            icon: History,
            label: t('detail.stat.retention'),
            value: project.max_builds ? t('detail.retention.lastN', { count: project.max_builds }) : t('detail.retention.unlimited'),
          },
        ]}
      />

      <Tabs
        value={tab}
        onValueChange={value => {
          const next = projectTabs.find(item => item.id === value)
          if (next) window.location.hash = target + next.path
        }}
        activationMode="manual"
        className="min-w-0 gap-5"
      >
        <TabsList variant="line" aria-label={t('detail.tabsLabel')} className="w-full justify-start gap-0 border-b px-0 sm:gap-4">
          {projectTabs.map(item => {
            const Icon = tabIcons[item.id]
            return (
              <TabsTrigger key={item.id} value={item.id} className="px-1.5 sm:flex-none sm:px-3">
                <Icon className="hidden sm:block" />{t(item.label)}
              </TabsTrigger>
            )
          })}
        </TabsList>
        <TabsContent value="builds">
          <Builds
            project={project}
            client={client}
            revision={buildRevision}
            onRefreshProjects={onRefreshProjects}
          />
        </TabsContent>
        <TabsContent value="tokens">
          <Tokens project={project} client={client} />
        </TabsContent>
        <TabsContent value="settings">
          <ProjectSettings
            project={project}
            client={client}
            onChanged={onChanged}
            onDeleted={onDeleted}
            onRefreshProjects={onRefreshProjects}
          />
        </TabsContent>
      </Tabs>

      {uploading ? (
        <UploadDialog
          client={client}
          projects={[project]}
          initialProject={project}
          close={() => setUploading(false)}
          onUploaded={() => {
            reloadBuilds(value => value + 1)
            onRefreshProjects()
            window.location.hash = target
          }}
        />
      ) : null}

      {sharingProject && project.project_url ? (
        <ShareModal
          title={t('grid.share', { name: project.name })}
          subtitle={`${platformName(project.platform)} · ${project.bundle_id}`}
          projectUrl={project.project_url}
          buildUrl={project.latest_install_url}
          defaultMode="project"
          passwordProtected={project.password_protected}
          close={() => setSharingProject(false)}
        />
      ) : null}
    </div>
  )
}

