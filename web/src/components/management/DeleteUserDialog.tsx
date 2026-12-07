import { Alert, Button, Group, Modal, Stack, Text } from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { useState } from 'react';
import { api } from '../../api';
import type { User } from '../../types';

export function DeleteUserDialog({ user, onClose, onDeleted }: { user: User; onClose(): void; onDeleted(): Promise<void> }) {
  const [error, setError] = useState('');
  const [deleting, setDeleting] = useState(false);
  const remove = async () => {
    setError(''); setDeleting(true);
    try {
      await api(`/admin/users/${user.id}`, { method: 'DELETE' });
      await onDeleted();
      notifications.show({ color: 'teal', message: `${user.displayName} deleted` });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Unable to delete user');
    } finally { setDeleting(false); }
  };
  return <Modal opened onClose={onClose} title="Delete user" centered closeOnEscape={!deleting} closeOnClickOutside={!deleting} withCloseButton={!deleting}>
    <Stack>
      {error && <Alert color="red">{error}</Alert>}
      <Text>Delete <strong>{user.displayName}</strong> ({user.email})? Their sign-in and access will be removed. Existing issue and comment history will remain.</Text>
      <Group justify="flex-end">
        <Button variant="default" onClick={onClose} disabled={deleting} data-autofocus>Cancel</Button>
        <Button color="red.6" onClick={() => void remove()} loading={deleting}>Delete user</Button>
      </Group>
    </Stack>
  </Modal>;
}
