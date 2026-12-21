import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { ProjectSettings } from './ProjectSettings'
import { fakeClient, ok, project } from './test/fixtures'

function setup(buildCount: number, maxBuilds = 0) {
  const current = { ...project, build_count: buildCount, max_builds: maxBuilds }
  const handlers = {
    projectsUpdate: vi.fn(() => ok({ project: current })),
  }
  render(
    <ProjectSettings
      project={current}
      client={fakeClient(handlers)}
      onChanged={vi.fn()}
      onDeleted={vi.fn()}
      onRefreshProjects={vi.fn()}
    />,
  )
  return { handlers, user: userEvent.setup() }
}

async function setLimit(user: ReturnType<typeof userEvent.setup>, value: string) {
  const input = screen.getByLabelText('Maximum builds to keep')
  await user.clear(input)
  await user.type(input, value)
  await user.click(screen.getByRole('button', { name: 'Save project and webhook' }))
}

describe('ProjectSettings', () => {
  it('asks before a lower retention limit deletes builds, and saves nothing on cancel', async () => {
    const { handlers, user } = setup(5)
    await setLimit(user, '2')

    const dialog = await screen.findByRole('alertdialog')
    expect(within(dialog).getByText('Delete 3 older builds?')).toBeInTheDocument()
    expect(handlers.projectsUpdate).not.toHaveBeenCalled()

    await user.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
    expect(handlers.projectsUpdate).not.toHaveBeenCalled()
  })

  it('saves the lower limit once confirmed', async () => {
    const { handlers, user } = setup(5)
    await setLimit(user, '2')
    const dialog = await screen.findByRole('alertdialog')
    await user.click(within(dialog).getByRole('button', { name: 'Save and delete' }))
    await waitFor(() => expect(handlers.projectsUpdate).toHaveBeenCalledTimes(1))
    expect(handlers.projectsUpdate).toHaveBeenCalledWith('100', expect.objectContaining({ max_builds: 2 }))
  })

  it('sends the chosen webhook message format', async () => {
    const { handlers, user } = setup(0)
    expect(screen.getByText('Sends the APDS JSON payload, for your own receiver.')).toBeInTheDocument()
    await user.click(screen.getByLabelText('Message format'))
    await user.click(await screen.findByRole('option', { name: 'DingTalk bot' }))
    expect(screen.getByText(/Sends a chat message with the version/)).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Save project and webhook' }))
    await waitFor(() => expect(handlers.projectsUpdate).toHaveBeenCalledWith('100', expect.objectContaining({ webhook_format: 'dingtalk' })))
  })

  it('saves without asking when no build would be deleted', async () => {
    const { handlers, user } = setup(2)
    await setLimit(user, '2')
    await waitFor(() => expect(handlers.projectsUpdate).toHaveBeenCalledTimes(1))
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()

    await setLimit(user, '0')
    await waitFor(() => expect(handlers.projectsUpdate).toHaveBeenCalledTimes(2))
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  })
})
