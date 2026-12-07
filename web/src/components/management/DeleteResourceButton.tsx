import { ActionIcon, Button } from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { IconTrash } from '@tabler/icons-react';
import { api } from '../../api';

export function DeleteResourceButton({ endpoint, name, kind, compact = false, onDeleted }: {
  endpoint: string;
  name: string;
  kind: 'organization' | 'team';
  compact?: boolean;
  onDeleted(): void | Promise<void>;
}) {
  const remove = async () => {
    const explanation = kind === 'organization'
      ? 'Only an organization with no teams or projects can be deleted.'
      : 'Its memberships and project access grants will be removed.';
    if (!window.confirm(`Delete ${name}? ${explanation}`)) return;
    try {
      await api(endpoint, { method: 'DELETE' });
      notifications.show({ color: 'teal', message: `${kind === 'team' ? 'Team' : 'Organization'} deleted` });
      await onDeleted();
    } catch (cause) {
      notifications.show({ color: 'red', message: cause instanceof Error ? cause.message : `Unable to delete ${kind}` });
    }
  };
  if (compact) {
    return <ActionIcon color="red" variant="subtle" aria-label={`Delete ${name}`} onClick={() => void remove()}><IconTrash size={17} /></ActionIcon>;
  }
  return <Button color="red" variant="outline" leftSection={<IconTrash size={16} />} onClick={() => void remove()}>Delete organization</Button>;
}
