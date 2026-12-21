import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import SystemSettings from './SystemSettings'
import { fakeClient, ok } from './test/fixtures'

const gib = 1024 ** 3

function setup(disk: { disk_free_bytes?: number; disk_total_bytes?: number; disk_low?: boolean }) {
  const handlers = {
    systemSettingsList: vi.fn(() => ok({ version: 'test', max_upload_bytes: gib })),
    systemOverviewList: vi.fn(() => ok({ project_count: 1, ready_build_count: 2, total_file_size: 3 * gib, ...disk })),
  }
  render(<SystemSettings client={fakeClient(handlers)} />)
}

describe('SystemSettings disk space', () => {
  it('shows free disk space and warns when the disk is almost full', async () => {
    setup({ disk_free_bytes: gib, disk_total_bytes: 100 * gib, disk_low: true })
    expect(await screen.findByText('1.00 GiB free of 100.00 GiB on disk')).toBeInTheDocument()
    expect(screen.getByRole('alert')).toHaveTextContent('The storage disk is almost full')
  })

  it('does not warn while there is room', async () => {
    setup({ disk_free_bytes: 50 * gib, disk_total_bytes: 100 * gib, disk_low: false })
    expect(await screen.findByText('50.00 GiB free of 100.00 GiB on disk')).toBeInTheDocument()
    expect(screen.queryByText(/almost full/)).not.toBeInTheDocument()
  })
})
