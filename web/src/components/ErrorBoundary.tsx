import { Component, type ReactNode } from "react";

type State = { error: Error | null };

export class ErrorBoundary extends Component<{ children: ReactNode }, State> {
  state: State = { error: null };

  static getDerivedStateFromError(error: Error): State {
    return { error };
  }

  componentDidCatch(error: Error) {
    console.error(error);
  }

  render() {
    if (!this.state.error) return this.props.children;
    return (
      <div className="notfound">
        <h1 className="display">Something broke</h1>
        <p className="muted">An unexpected error occurred while rendering this page.</p>
        <pre className="crash">{this.state.error.message}</pre>
        <div className="row">
          <button className="btn btn-secondary" onClick={() => this.setState({ error: null })}>
            Try again
          </button>
          <a className="btn btn-primary" href="/">
            Go home
          </a>
        </div>
      </div>
    );
  }
}
