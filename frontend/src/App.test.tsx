import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import App from './App';

describe('ZentFlow 2.0 Web UI', () => {
  it('renders navigation tabs and core sections', () => {
    render(<App />);
    expect(screen.getByText('ZentFlow')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Dashboard/i })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Devices/i })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Transfers/i })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Settings/i })).toBeInTheDocument();
  });
});
