import { Button } from '@mantine/core';
import { IconArrowRight } from '@tabler/icons-react';
import { Link } from 'react-router-dom';
import type { Project } from '../types';

// OpenBoardLink is a project card's link to its board. Its ::after covers the
// card (see .project-card in styles.css), so a click anywhere on the card opens
// the board, while the card's other buttons sit above it. Its name adds the
// project's to the visible text, so a page of cards isn't a list of identical
// links to screen readers.
export function OpenBoardLink({ project }: { project: Pick<Project, 'id' | 'name'> }) {
  return <Button component={Link} to={`/projects/${project.id}`} variant="light" size="xs" className="project-card-link" aria-label={`Open board for ${project.name}`} rightSection={<IconArrowRight size={14} />}>Open board</Button>;
}
