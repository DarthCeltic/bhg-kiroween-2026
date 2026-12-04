package com.bhg.syntheticapproval;

import android.app.Activity;
import android.graphics.Typeface;
import android.os.Bundle;
import android.view.ViewGroup;
import android.widget.Button;
import android.widget.CheckBox;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import java.util.List;

public final class MainActivity extends Activity {
    private int spacing;

    @Override
    public void onCreate(Bundle savedState) {
        super.onCreate(savedState);
        spacing = Math.round(16 * getResources().getDisplayMetrics().density);
        showScenario(SyntheticApprovalAdapter.Scenario.CONSUMED);
    }

    private void showScenario(final SyntheticApprovalAdapter.Scenario scenario) {
        final SyntheticApprovalAdapter adapter = new SyntheticApprovalAdapter(scenario);
        final DeviceApprovalContract.Approval approval;
        try {
            approval = adapter.readApproval();
        } catch (DeviceApprovalContract.ContractException ex) {
            showReadError();
            return;
        }

        ScrollView scroll = new ScrollView(this);
        LinearLayout page = new LinearLayout(this);
        page.setOrientation(LinearLayout.VERTICAL);
        page.setPadding(spacing, spacing, spacing, spacing);
        scroll.addView(page, new ScrollView.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));

        TextView title = addText(page, "BHG synthetic approval companion", 24, true);
        title.setContentDescription("BHG synthetic approval companion");
        addText(page, "DETERMINISTIC FIXTURE ONLY", 13, true);
        addText(page, "Not paired to a phone or owner. This sample makes no network calls and cannot approve, execute, or alter an action.", 15, false);

        Button consumedExample = new Button(this);
        consumedExample.setText("Show consumed result example");
        consumedExample.setEnabled(scenario != SyntheticApprovalAdapter.Scenario.CONSUMED);
        consumedExample.setOnClickListener(view -> showScenario(SyntheticApprovalAdapter.Scenario.CONSUMED));
        page.addView(consumedExample, fullWidth());

        Button revokedExample = new Button(this);
        revokedExample.setText("Show revoked challenge example");
        revokedExample.setEnabled(scenario != SyntheticApprovalAdapter.Scenario.REVOKED);
        revokedExample.setOnClickListener(view -> showScenario(SyntheticApprovalAdapter.Scenario.REVOKED));
        page.addView(revokedExample, fullWidth());

        Button expiredExample = new Button(this);
        expiredExample.setText("Show expired challenge example");
        expiredExample.setEnabled(scenario != SyntheticApprovalAdapter.Scenario.EXPIRED);
        expiredExample.setOnClickListener(view -> showScenario(SyntheticApprovalAdapter.Scenario.EXPIRED));
        page.addView(expiredExample, fullWidth());

        addSection(page, "Exact challenge");
        List<ApprovalReviewModel.Field> fields = ApprovalReviewModel.fields(approval);
        for (ApprovalReviewModel.Field field : fields) addField(page, field.label, field.value);

        if (ApprovalReviewModel.canRecoverExistingResult(approval)) {
            addSection(page, "Recover the existing result");
            addText(page, "Recovery reads the same consumed operation result. It does not execute a second action.", 15, false);
            final CheckBox confirm = new CheckBox(this);
            confirm.setText("I reviewed this exact consumed synthetic challenge and confirm result recovery.");
            confirm.setTextSize(15);
            page.addView(confirm, fullWidth());

            final Button recover = new Button(this);
            recover.setText("Recover existing result");
            recover.setEnabled(false);
            page.addView(recover, fullWidth());

            final TextView resultView = addText(page, "", 15, false);
            confirm.setOnCheckedChangeListener((button, checked) -> recover.setEnabled(checked));
            recover.setOnClickListener(view -> {
                try {
                    DeviceApprovalContract.RecoveredResult result = adapter.recoverExistingResult(approval, confirm.isChecked());
                    resultView.setText("Synthetic result recovered\nItem: " + result.itemId +
                            "\nVersion: " + result.version + "\nCursor: " + result.cursor +
                            "\nExisting result replay: " + result.replayed +
                            "\n" + result.title + "\n" + result.body);
                    resultView.setContentDescription("Existing result recovered; no second action was executed");
                } catch (DeviceApprovalContract.ContractException ex) {
                    resultView.setText("Result recovery was denied. Reload the exact challenge and review its current state.");
                }
            });
        } else {
            addSection(page, "Result recovery unavailable");
            addText(page, "This challenge is not in the consumed state. No result recovery action is offered.", 15, false);
        }

        setContentView(scroll);
    }

    private void showReadError() {
        TextView message = new TextView(this);
        message.setText("The synthetic approval fixture could not be read. No action was sent.");
        message.setPadding(spacing, spacing, spacing, spacing);
        setContentView(message);
    }

    private TextView addText(LinearLayout parent, String value, int size, boolean bold) {
        TextView text = new TextView(this);
        text.setText(value);
        text.setTextSize(size);
        if (bold) text.setTypeface(null, Typeface.BOLD);
        text.setPadding(0, spacing / 3, 0, spacing / 3);
        parent.addView(text, fullWidth());
        return text;
    }

    private void addSection(LinearLayout parent, String title) {
        addText(parent, title, 18, true);
    }

    private void addField(LinearLayout parent, String label, String value) {
        TextView field = addText(parent, label + "\n" + value, 15, false);
        field.setTextIsSelectable(true);
    }

    private LinearLayout.LayoutParams fullWidth() {
        return new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
    }
}
