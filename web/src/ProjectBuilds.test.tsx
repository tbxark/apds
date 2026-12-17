import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { Distributionv1BuildStatus } from './api/swagger/Api'
import { Builds } from './ProjectBuilds'
import { fakeClient, ok, project } from './test/fixtures'

const ready = Distributionv1BuildStatus.BuildStatusBUILDSTATUSREADY

function entry(id: string, version: string, build: string) {
  return { build: { upload_id: id, bundle_version: version, build_number: build, status: ready, app_title: 'Demo' }, install_url: 'https://apps.example.com/get/' + id }
}

function setup(builds = [entry('a', '1.0.0', '1'), entry('b', '1.1.0', '2')]) {
  const handlers = {
    projectsBuildsList: vi.fn(() => ok({ builds, total_size: builds.length, total_page: 1 })),
    buildsDelete: vi.fn(() => Promise.resolve({})),
    buildsBatchDeleteCreate: vi.fn(() => ok({ deleted_upload_ids: ['a', 'b'] })),
    projectsBuildsCleanupCreate: vi.fn(() => ok({ removed_count: 3 })),
  }
  const onRefreshProjects = vi.fn()
  render(<Builds project={project} client={fakeClient(handlers)} revision={0} onRefreshProjects={onRefreshProjects} />)
  return { handlers, onRefreshProjects, user: userEvent.setup() }
}

describe('Builds', () => {
  it('lists the builds of the project, newest request first page', async () => {
    const { handlers } = setup()
    expect(await screen.findByText('v1.0.0 (1)')).toBeInTheDocument()
    expect(screen.getByText('v1.1.0 (2)')).toBeInTheDocument()
    expect(handlers.projectsBuildsList).toHaveBeenCalledWith('100', { page: 0, page_size: 20, query: undefined, status: 'all' }, expect.anything())
  })

  it('shows the empty state when there are no builds', async () => {
    setup([])
    expect(await screen.findByText('No builds yet')).toBeInTheDocument()
  })

  it('searches the server after typing stops, and says so when nothing matches', async () => {
    const { handlers, user } = setup()
    await screen.findByText('v1.0.0 (1)')
    handlers.projectsBuildsList.mockImplementation(() => ok({ builds: [], total_size: 0, total_page: 0 }))
    await user.type(screen.getByLabelText('Filter builds'), ' crash fix ')
    await waitFor(() => expect(handlers.projectsBuildsList).toHaveBeenLastCalledWith(
      '100', { page: 0, page_size: 20, query: 'crash fix', status: 'all' }, expect.anything(),
    ))
    // One request for the whole phrase: typing is debounced.
    expect(handlers.projectsBuildsList).toHaveBeenCalledTimes(2)
    expect(await screen.findByText('No matching builds')).toBeInTheDocument()
  })

  it('deletes one build after confirmation and refreshes the project', async () => {
    const { handlers, onRefreshProjects, user } = setup()
    await screen.findByText('v1.0.0 (1)')
    const row = screen.getByText('v1.0.0 (1)').closest('tr')!
    await user.click(within(row).getByRole('button', { name: /delete/i }))
    expect(handlers.buildsDelete).not.toHaveBeenCalled()
    const dialog = await screen.findByRole('alertdialog')
    await user.click(within(dialog).getByRole('button', { name: /delete/i }))
    await waitFor(() => expect(handlers.buildsDelete).toHaveBeenCalledWith('a'))
    await waitFor(() => expect(onRefreshProjects).toHaveBeenCalled())
    await waitFor(() => expect(handlers.projectsBuildsList).toHaveBeenCalledTimes(2))
  })

  it('deletes the selected builds in one request', async () => {
    const { handlers, user } = setup()
    await screen.findByText('v1.0.0 (1)')
    await user.click(screen.getByRole('checkbox', { name: /select all/i }))
    expect(screen.getByText('2 selected')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Delete selected' }))
    const dialog = await screen.findByRole('alertdialog')
    await user.click(within(dialog).getByRole('button', { name: 'Delete selected' }))
    await waitFor(() => expect(handlers.buildsBatchDeleteCreate).toHaveBeenCalledWith({ upload_ids: ['a', 'b'] }))
  })

  it('refuses a cleanup count of zero without calling the server', async () => {
    const { handlers, user } = setup()
    await screen.findByText('v1.0.0 (1)')
    await user.click(screen.getByRole('button', { name: 'Clean up' }))
    const dialog = await screen.findByRole('dialog')
    const keep = within(dialog).getByLabelText('Number of newest builds to keep')
    await user.clear(keep)
    await user.type(keep, '0')
    await user.click(within(dialog).getByRole('button', { name: 'Delete older builds' }))
    expect(keep).toBeInvalid()
    expect(handlers.projectsBuildsCleanupCreate).not.toHaveBeenCalled()

    await user.clear(keep)
    await user.type(keep, '5')
    await user.click(within(dialog).getByRole('button', { name: 'Delete older builds' }))
    await waitFor(() => expect(handlers.projectsBuildsCleanupCreate).toHaveBeenCalledWith('100', { keep_latest: 5 }))
  })
})
