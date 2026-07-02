import LoginForm from "./login-form";

export default function LoginPage() {
  return (
    <div className="login-page">
      <div className="login-card">
        <h1>Cortex</h1>
        <p className="muted" style={{ marginTop: -8, marginBottom: 18 }}>Sign in to the admin dashboard</p>
        <LoginForm />
      </div>
    </div>
  );
}
