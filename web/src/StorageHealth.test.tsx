import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import StorageHealth from './StorageHealth'
import { fakeClient, ok } from './test/fixtures'

const clean = { scanned_files: 3, scanned_bytes: 3072, orphan_files: 0, orphan_bytes: 0, unrecognized_files: 0, missing_builds: 0 }
const dirty = { ...clean, orphan_files: 2, orphan_bytes: 2048, unrecognized_files: 1, missing_builds: 1, missing_upload_ids: ['aaaa-1111'] }

function setup(first: object, second: object = clean) {
  const handlers = {
    systemStorageList: vi.fn().mockReturnValueOnce(ok(first)).mockReturnValue(ok(second)),
    systemStorageCleanupCreate: vi.fn(() => ok({ removed_files: 2, removed_bytes: 2048 })),
  }
  render(<StorageHealth client={fakeClient(handlers)} />)
  return { handlers, user: userEvent.setup() }
}

describe('StorageHealth', () => {
  it('scans nothing until asked, then says when storage is clean', async () => {
    const { handlers, user } = setup(clean)
    expect(handlers.systemStorageList).not.toHaveBeenCalled()
    await user.click(screen.getByRole('button', { name: 'Check storage' }))
    expect(await screen.findByText('Everything in storage matches the database.')).toBeInTheDocument()
    expect(screen.queryByText('Orphan files')).not.toBeInTheDocument()
  })

  it('lists orphans, other files and builds with a missing package', async () => {
    const { user } = setup(dirty)
    await user.click(screen.getByRole('button', { name: 'Check storage' }))
    expect(await screen.findByText('2 files · 2 KiB')).toBeInTheDocument()
    expect(screen.getByText('Other files')).toBeInTheDocument()
    expect(screen.getByText('aaaa-1111')).toBeInTheDocument()
    expect(screen.queryByText('Everything in storage matches the database.')).not.toBeInTheDocument()
  })

  it('removes orphans only after confirmation, then checks again', async () => {
    const { handlers, user } = setup(dirty)
    await user.click(screen.getByRole('button', { name: 'Check storage' }))
    await user.click(await screen.findByRole('button', { name: 'Remove orphan files' }))
    expect(handlers.systemStorageCleanupCreate).not.toHaveBeenCalled()
    const dialog = await screen.findByRole('alertdialog')
    expect(within(dialog).getByText('Remove 2 orphan files?')).toBeInTheDocument()
    await user.click(within(dialog).getByRole('button', { name: 'Remove orphan files' }))
    await waitFor(() => expect(handlers.systemStorageCleanupCreate).toHaveBeenCalledTimes(1))
    await waitFor(() => expect(handlers.systemStorageList).toHaveBeenCalledTimes(2))
    expect(await screen.findByText('Everything in storage matches the database.')).toBeInTheDocument()
  })

  it('shows a failed check', async () => {
    const handlers = { systemStorageList: vi.fn(() => Promise.reject(new Error('disk unreadable'))), systemStorageCleanupCreate: vi.fn() }
    render(<StorageHealth client={fakeClient(handlers)} />)
    await userEvent.setup().click(screen.getByRole('button', { name: 'Check storage' }))
    expect(await screen.findByText('disk unreadable')).toBeInTheDocument()
  })
})
