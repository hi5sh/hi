// ---------------------------------------------------------------------------
// signing in

function showSignin() {
  if (window.hiPresence) hiPresence.stop();
  $("work").hidden = true;
  $("signin").hidden = false;
  const params = new URLSearchParams(location.search);
  if (params.has("ended")) {
    $("signin-ended").hidden = false;
    history.replaceState(null, "", "/");
  }
  document.title = "Admin page: sign in";
}

// Signing in by email (hi_people.md): an admin whose email the machine
// knows gets a link and a code.
let emailRequest = "";
let emailVia = "email";
$("email-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const address = $("email-address").value.trim();
  if (!/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(address)) { $("email-said").textContent = "Type your email address."; $("email-address").focus(); return; }
  const via = event.submitter && event.submitter.value === "slack" ? "slack" : "email";
  const buttons = $("email-form").querySelectorAll("button");
  buttons.forEach((b) => { b.disabled = true; });
  try {
    const answer = await api("/api/email", { email: address, via });
    emailRequest = answer.request;
    emailVia = via;
    $("email-code-label").textContent = via === "slack" ? "The six digits in the Slack DM" : "The six digits in the email";
    $("email-said").textContent = answer.text;
    $("code-form").hidden = false;
    $("email-code").focus();
  } catch (e) { $("email-said").textContent = e.message; }
  buttons.forEach((b) => { b.disabled = false; });
});
$("code-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const code = $("email-code").value.replace(/\s/g, "");
  if (!/^[0-9]{6}$/.test(code)) { $("email-said").textContent = "Type the six digits from the " + (emailVia === "slack" ? "Slack DM." : "email."); $("email-code").focus(); return; }
  try {
    await api("/api/email/code", { request: emailRequest, code });
    location.href = "/";
  } catch (e) { $("email-said").textContent = e.message; }
});

$("signout").addEventListener("click", async () => {
  try { await api("/api/signout", {}); } catch (e) { /* signed out anyway */ }
  showSignin();
});

