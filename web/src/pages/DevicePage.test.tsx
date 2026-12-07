import { MantineProvider } from '@mantine/core';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api, jsonBody } from '../api';
import { DevicePage } from './DevicePage';

vi.mock('../api', () => ({ api: vi.fn(), jsonBody: vi.fn((value: unknown) => ({ body: JSON.stringify(value) })) }));
const apiMock = vi.mocked(api);
const jsonBodyMock = vi.mocked(jsonBody);

describe('DevicePage', () => {
  beforeEach(() => { apiMock.mockReset(); jsonBodyMock.mockReset(); jsonBodyMock.mockImplementation((value) => ({ body: JSON.stringify(value) })); });

  it('uppercases a supplied code and authorizes the CLI', async () => {
    apiMock.mockResolvedValue(undefined as never);
    render(<MantineProvider><MemoryRouter initialEntries={['/device?code=abcd-2345']}><DevicePage /></MemoryRouter></MantineProvider>);
    expect(screen.getByLabelText('Device code')).toHaveValue('abcd-2345');
    fireEvent.change(screen.getByLabelText('Device code'), { target: { value: 'wxyz-9876' } });
    expect(screen.getByLabelText('Device code')).toHaveValue('WXYZ-9876');
    fireEvent.click(screen.getByRole('button', { name: 'Authorize device' }));
    expect(await screen.findByText('Device authorized')).toBeInTheDocument();
    expect(apiMock).toHaveBeenCalledWith('/auth/device/approve', expect.objectContaining({ method: 'POST' }));
  });

  it('disables empty approval and reports a request construction failure', async () => {
    jsonBodyMock.mockImplementationOnce(() => { throw new Error('Approval denied'); });
    render(<MantineProvider><MemoryRouter><DevicePage /></MemoryRouter></MantineProvider>);
    const button = screen.getByRole('button', { name: 'Authorize device' });
    expect(button).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Device code'), { target: { value: 'TEST-1234' } });
    const enabledButton = screen.getByRole('button', { name: 'Authorize device' });
    expect(enabledButton).toBeEnabled();
    await act(async () => { fireEvent.click(enabledButton); });
    expect(await screen.findByText('Approval denied')).toBeInTheDocument();
  });
});
