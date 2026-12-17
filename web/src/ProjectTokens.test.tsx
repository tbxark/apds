import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { Tokens } from './ProjectTokens'
import { fakeClient, ok, project } from './test/fixtures'

const secret = 'S'.repeat(40)

function setup(tokens = [{ id: '1', name: 'release', prefix: 'abcd1234' }]) {
  const handlers = {
    systemSettingsList: vi.fn(() => ok({ public_base_url: 'https://apps.example.com' })),
    projectsTokensList: vi.fn(() => ok({ tokens, total_size: tokens.length, total_page: 1 })),
    projectsTokensCreate: vi.fn(() => ok({ secret, token: { id: '2', name: 'ci' } })),
    tokensDelete: vi.fn(() => Promise.resolve({})),
  }
  render(<Tokens project={project} client={fakeClient(handlers)} />)
  return { handlers, user: userEvent.setup() }
}

describe('Tokens', () => {
  it('lists the active tokens of the project', async () => {
    const { handlers } = setup()
    expect(await screen.findByText('release')).toBeInTheDocument()
    expect(screen.getByText('abcd1234…')).toBeInTheDocument()
    expect(handlers.projectsTokensList).toHaveBeenCalledWith('100', { page: 0, page_size: 20 }, expect.anything())
  })

  it('shows the empty state without tokens', async () => {
    setup([])
    expect(await screen.findByText('No active tokens')).toBeInTheDocument()
  })

  it('shows a new token once and forgets it when the window closes', async () => {
    const { handlers, user } = setup()
    await screen.findByText('release')
    await user.click(screen.getByRole('button', { name: 'Issue token' }))
    await user.type(screen.getByLabelText('Token name'), 'ci')
    await user.click(screen.getByRole('button', { name: 'Issue' }))

    expect(handlers.projectsTokensCreate).toHaveBeenCalledWith('100', { name: 'ci' })
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getAllByText(new RegExp(secret)).length).toBeGreaterThan(0)

    await user.click(within(dialog).getByRole('button', { name: 'Done' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(screen.queryByText(new RegExp(secret))).not.toBeInTheDocument()
    // The list is reloaded to include the new token.
    await waitFor(() => expect(handlers.projectsTokensList).toHaveBeenCalledTimes(2))
  })

  it('does not submit a token name with characters the server rejects', async () => {
    const { handlers, user } = setup()
    await screen.findByText('release')
    await user.click(screen.getByRole('button', { name: 'Issue token' }))
    await user.type(screen.getByLabelText('Token name'), 'bad name')
    await user.click(screen.getByRole('button', { name: 'Issue' }))
    expect(handlers.projectsTokensCreate).not.toHaveBeenCalled()
  })

  it('reports a failed issue inside the dialog', async () => {
    const { handlers, user } = setup()
    handlers.projectsTokensCreate.mockRejectedValue(new Error('quota exceeded'))
    await screen.findByText('release')
    await user.click(screen.getByRole('button', { name: 'Issue token' }))
    await user.type(screen.getByLabelText('Token name'), 'ci')
    await user.click(screen.getByRole('button', { name: 'Issue' }))
    expect(await screen.findByText('quota exceeded')).toBeInTheDocument()
    expect(screen.getByRole('dialog')).toBeInTheDocument()
  })

  it('revokes a token only after confirmation', async () => {
    const { handlers, user } = setup()
    await screen.findByText('release')
    await user.click(screen.getByRole('button', { name: 'Revoke' }))
    expect(handlers.tokensDelete).not.toHaveBeenCalled()
    const dialog = await screen.findByRole('alertdialog')
    await user.click(within(dialog).getByRole('button', { name: 'Revoke' }))
    await waitFor(() => expect(handlers.tokensDelete).toHaveBeenCalledWith('1'))
  })
})
