import { Link } from "react-router";
import { ArrowLeft } from "lucide-react";

export default function NotFound() {
  return (
    <div className="notfound">
      <div className="notfound-frame" aria-hidden="true">
        <span className="display">404</span>
      </div>
      <h1 className="display">Nothing on display here</h1>
      <p className="muted">The page you are looking for has moved, or never existed.</p>
      <Link to="/" className="btn btn-secondary">
        <ArrowLeft /> Back home
      </Link>
    </div>
  );
}
