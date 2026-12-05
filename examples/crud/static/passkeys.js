// Passkey buttons: data-passkey="register" on the account page,
// data-passkey="login" on the login page. A static file, so that the
// Content-Security-Policy needs no inline script.
async function post(url, body) {
  const init = { method: "POST", credentials: "same-origin", headers: { Accept: "application/json" } };
  if (body !== undefined) {
    init.headers["Content-Type"] = "application/json";
    init.body = JSON.stringify(body);
  }
  const r = await fetch(url, init);
  if (!r.ok) {
    const p = await r.json().catch(() => ({}));
    throw new Error(p.detail || r.statusText);
  }
  return r.status === 204 ? null : r.json();
}

document.addEventListener("click", async (event) => {
  const button = event.target.closest("[data-passkey]");
  if (!button) return;
  const status = document.getElementById("passkey-status");
  status.textContent = "";
  try {
    if (!window.PublicKeyCredential || !PublicKeyCredential.parseCreationOptionsFromJSON) {
      throw new Error("This browser does not support passkeys.");
    }
    if (button.dataset.passkey === "register") {
      const options = await post("/account/passkeys/options");
      const credential = await navigator.credentials.create({
        publicKey: PublicKeyCredential.parseCreationOptionsFromJSON(options),
      });
      await post("/account/passkeys", { credential: credential.toJSON() });
      location.reload();
    } else {
      const options = await post("/login/passkey/options");
      const credential = await navigator.credentials.get({
        publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(options),
      });
      await post("/login/passkey", { credential: credential.toJSON() });
      location.assign("/");
    }
  } catch (err) {
    status.textContent = err.name === "NotAllowedError" ? "Cancelled." : err.message;
  }
});
